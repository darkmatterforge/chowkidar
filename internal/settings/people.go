package settings

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/secret"
)

// What a group, or a key, may do.
const (
	MayLook = "look"       // see the dashboard
	MayAct  = "act"        // restart, pause and update as well
	MayAll  = "everything" // change the settings too
)

// levels are what a group may do, from the least to the most.
var levels = []string{MayLook, MayAct, MayAll}

// IDs of the two groups a new install has.
const (
	Admins  = "admin"
	Readers = "read-only"
)

// SignIn guards the web page.
type SignIn struct {
	Off    bool          `json:"off"`
	Groups []AccessGroup `json:"groups"`
	People []Person      `json:"people"`
	SSO    SSO           `json:"sso"`
	Keys   []Key         `json:"keys"`
}

// AccessGroup says what the people in it may do.
type AccessGroup struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	May  string   `json:"may"`
	From []string `json:"from"` // groups of the sign-in server whose people belong here
}

// Person is someone who may sign in, with a password, through the sign-in server, or both.
type Person struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Group    string      `json:"group"`
	Off      bool        `json:"off"` // may not come in for now
	Made     time.Time   `json:"made"`
	Password secret.Text `json:"password" yaml:"-"` // a new one, on its way in from a form
	Hash     string      `json:"-"`                 // bcrypt
	// The sign-in server and the name it knows someone by, which unlike the one shown never changes.
	Issuer  string `json:"issuer"`
	Subject string `json:"-"`
	Linked  bool   `json:"linked"` // the group came from the sign-in server, and follows it
}

// SSO is signing in through a person's own sign-in server, over OpenID Connect.
type SSO struct {
	On       bool        `json:"on"`
	Name     string      `json:"name"` // on the button
	Issuer   string      `json:"issuer"`
	ClientID string      `json:"clientID"`
	Secret   secret.Text `json:"secret"`
	Scopes   []string    `json:"scopes"`   // to ask for beside the usual ones
	Claim    string      `json:"claim"`    // where the server lists someone's groups; empty: groups
	Newcomer string      `json:"newcomer"` // the group for anyone no other group is linked to; empty: they stay out
}

// Key lets a script or another app in, without a sign-in.
type Key struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	May  string    `json:"may"` // MayLook or MayAct
	Made time.Time `json:"made"`
	Hash string    `json:"-"`
}

// defaultSignIn has the two groups most people need, and lets newcomers only look.
func defaultSignIn() SignIn {
	return SignIn{
		Groups: []AccessGroup{{ID: Admins, Name: "Admin", May: MayAll}, {ID: Readers, Name: "Read only", May: MayLook}},
		SSO:    SSO{Newcomer: Readers},
	}
}

// Owner is the first person: an admin with a password.
func Owner(name, hash string) Person {
	return Person{ID: NewID(), Name: name, Group: Admins, Hash: hash, Made: time.Now().UTC()}
}

// NewID makes a short ID that nothing else has.
func NewID() string { return strings.ToLower(secret.New().Reveal()[:12]) }

// Person finds someone by ID.
func (s SignIn) Person(id string) (Person, bool) {
	return first(s.People, func(p Person) bool { return p.ID == id })
}

// ByName finds someone with a password by name, in capitals or not.
func (s SignIn) ByName(name string) (Person, bool) {
	return first(s.People, func(p Person) bool { return p.Hash != "" && strings.EqualFold(p.Name, strings.TrimSpace(name)) })
}

// BySubject finds someone the sign-in server knows.
func (s SignIn) BySubject(issuer, subject string) (Person, bool) {
	return first(s.People, func(p Person) bool { return p.Subject != "" && p.Issuer == issuer && p.Subject == subject })
}

func first[T any](list []T, is func(T) bool) (none T, ok bool) {
	if i := slices.IndexFunc(list, is); i >= 0 {
		return list[i], true
	}
	return none, false
}

// Place says which group someone belongs to, and whether that follows the sign-in server.
// theirs are the groups they have there. A linked group wins, the one that may do the
// most first; without one, someone who had a linked group is a newcomer again, and
// everyone else stays where a person put them. So does whoever has a password here: it
// must open the same doors as the sign-in server does.
func (s SignIn) Place(p Person, theirs []string) (group AccessGroup, linked bool) {
	if p.Hash == "" && p.Issuer != "" {
		var best AccessGroup
		for _, g := range s.Groups {
			if g.has(theirs) && slices.Index(levels, g.May) > slices.Index(levels, best.May) {
				best = g
			}
		}
		if best.ID != "" {
			return best, true
		}
		if p.Linked || p.Group == "" {
			p.Group = s.SSO.Newcomer
		}
	}
	group, _ = first(s.Groups, func(g AccessGroup) bool { return g.ID == p.Group })
	return group, false
}

func (g AccessGroup) has(theirs []string) bool {
	return slices.ContainsFunc(g.From, func(f string) bool {
		return slices.ContainsFunc(theirs, func(t string) bool { return t != "" && strings.EqualFold(strings.TrimSpace(f), t) })
	})
}

// May says what someone may do right now, or nothing when they may not come in. theirs is
// nil for someone who came in with a password.
func (s SignIn) May(p Person, theirs []string) string {
	through := theirs != nil || p.Hash == "" && p.Issuer != ""
	if p.Off || through && (!s.SSO.On || p.Issuer != s.SSO.Issuer) {
		return ""
	}
	g, _ := s.Place(p, theirs)
	return g.May
}

// Admit writes down who came in through the sign-in server: a new person, or an old one
// whose name or group is another now. Someone who has a password here under the same name
// becomes one person with it. It says who that is, and what they may do.
func (s *SignIn) Admit(p Person, theirs []string) (Person, string) {
	was, known := s.BySubject(p.Issuer, p.Subject)
	if known {
		if was.Hash == "" { // with a password, the name is what they type to sign in
			was.Name = p.Name
		}
		p = was
	} else {
		p.ID, p.Made = NewID(), time.Now().UTC()
	}
	may := s.May(p, theirs)
	if may == "" {
		return p, "" // nobody who stays out is written down
	}
	g, linked := s.Place(p, theirs)
	p.Group, p.Linked = g.ID, linked
	if own, ok := s.sameAs(p, may); ok {
		own.Issuer, own.Subject = p.Issuer, p.Subject
		s.People = slices.DeleteFunc(s.People, func(o Person) bool { return o.ID == p.ID })
		p = own
	}
	if i := slices.IndexFunc(s.People, func(o Person) bool { return o.ID == p.ID }); i >= 0 {
		s.People[i] = p
	} else {
		s.People = append(s.People, p)
	}
	return p, may
}

// sameAs finds the account with a password that belongs to someone from the sign-in
// server: the one with their name. Anyone can pick a name on some servers, so it counts
// only when both may do the same, and nobody gets further by being taken for another.
func (s SignIn) sameAs(p Person, may string) (own Person, ok bool) {
	if p.Hash != "" {
		return Person{}, false
	}
	own, ok = s.ByName(p.Name)
	return own, ok && own.Issuer != p.Issuer && s.May(own, nil) == may
}

// problems of who may come in, and of what they may do.
func (s SignIn) problems(f *findings) {
	groups, names := map[string]bool{}, map[string]bool{}
	for _, g := range s.Groups {
		f.say(g.Name == "", "Give every group of users a name.")
		f.say(groups[g.ID] || g.ID == "", "Two groups of users share the ID %q.", g.ID)
		f.oneOf("What "+g.Name+" may do", g.May, levels...)
		groups[g.ID] = true
	}
	admin := false
	for _, p := range s.People {
		f.say(p.Name == "", "Give everyone a name.")
		f.say(!groups[p.Group], "%s is in a group that isn't there any more. Move its users to another group first.", p.Name)
		if p.Hash == "" && p.Issuer != "" {
			continue
		}
		name := strings.ToLower(p.Name)
		f.say(names[name], "Two people are both called %s.", p.Name)
		f.say(p.Hash == "", "%s needs a password.", p.Name)
		names[name] = true
		admin = admin || s.May(p, nil) == MayAll
	}
	f.say(
		!s.Off && len(s.People) > 0 && !admin,
		"Someone with a password must be able to do everything, or nobody could change the settings if your sign-in server is away.",
	)
	s.SSO.problems(f, groups)
	for _, k := range s.Keys {
		f.say(k.Name == "", "Give every key a name.")
		f.oneOf("What the key "+k.Name+" may do", k.May, MayLook, MayAct)
	}
}

func (s SSO) problems(f *findings, groups map[string]bool) {
	f.say(s.Newcomer != "" && !groups[s.Newcomer], "The default group for new users isn't there any more.")
	if !s.On {
		return
	}
	f.say(!isPage(s.Issuer), "Single sign-on needs the address of your sign-in server, starting with https://.")
	f.say(s.ClientID == "", "Single sign-on needs the client ID your sign-in server gave you.")
}

// GroupsClaim is where the sign-in server lists someone's groups.
func (s SSO) GroupsClaim() string { return cmp.Or(strings.TrimSpace(s.Claim), "groups") }

// keepSecrets puts back what a form never saw, and what only Chowkidar may write.
func (s *SignIn) keepSecrets(old SignIn) {
	s.SSO.Secret = s.SSO.Secret.Or(old.SSO.Secret)
	for i := range s.People {
		p := &s.People[i]
		was, known := old.Person(p.ID)
		p.Password, p.Name = "", strings.TrimSpace(p.Name)
		p.Hash = cmp.Or(p.Hash, was.Hash)
		p.Issuer, p.Subject, p.Made = was.Issuer, was.Subject, was.Made
		if !known {
			p.Made = time.Now().UTC()
		}
		p.Linked = was.Linked && p.Group == was.Group
	}
	// Only Chowkidar makes keys, so a form can rename or drop one but never add one.
	s.Keys = slices.DeleteFunc(s.Keys, func(k Key) bool {
		return find(old.Keys, func(o Key) bool { return o.ID == k.ID }).Hash == ""
	})
	for i := range s.Keys {
		k, was := &s.Keys[i], find(old.Keys, func(o Key) bool { return o.ID == s.Keys[i].ID })
		k.Hash, k.Made = was.Hash, was.Made
	}
}

// ForViewers is what someone sees who may not change the settings: enough to draw the
// dashboard, and nothing about people, addresses, scripts or logins.
func (s Settings) ForViewers() Settings {
	out := Settings{
		Server: Server{ScheduleZone: s.Server.ScheduleZone}, Look: s.Look, NewChecks: s.NewChecks, Groups: s.Groups,
		PausedApps: s.PausedApps, Windows: s.Windows, Updates: s.Updates, Data: Data{KeepHistory: s.Data.KeepHistory},
	}
	for _, h := range s.Hosts {
		out.Hosts = append(out.Hosts, Host{ID: h.ID, Kind: h.Kind, Name: h.Name, Off: h.Off})
	}
	for _, c := range s.Checks {
		c.HealthScript, c.Script, c.Target, c.Match.Env, c.Tell = "", "", Target{}, "", nil
		out.Checks = append(out.Checks, c)
	}
	return out
}
