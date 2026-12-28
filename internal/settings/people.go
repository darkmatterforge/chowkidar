package settings

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/secret"
)

// The roles: what a person, or a key, may do.
const (
	MayLook = "look"       // Read only: see the dashboard
	MayAct  = "act"        // Operator: restart, pause and update as well
	MayAll  = "everything" // Admin: change the settings too
)

// roles go from the one that may do the least to the one that may do the most.
var roles = []string{MayLook, MayAct, MayAll}

// SignIn guards the web page.
type SignIn struct {
	Off    bool     `json:"off"`
	People []Person `json:"people"`
	SSO    SSO      `json:"sso"`
	Keys   []Key    `json:"keys"`
}

// Person is someone who may sign in, with a password, through the sign-in server, or both.
type Person struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	May      string      `json:"may"`
	Off      bool        `json:"off"` // may not come in for now
	Made     time.Time   `json:"made"`
	Password secret.Text `json:"password" yaml:"-"` // a new one, on its way in from a form
	Hash     string      `json:"-"`                 // bcrypt
	// The sign-in server and the name it knows someone by, which unlike the one shown never changes.
	Issuer  string `json:"issuer"`
	Subject string `json:"-"`
	Linked  bool   `json:"linked"` // the role came from the sign-in server, and follows it
}

// SSO is signing in through a person's own sign-in server, over OpenID Connect.
type SSO struct {
	On       bool                `json:"on"`
	Name     string              `json:"name"` // on the button
	Issuer   string              `json:"issuer"`
	ClientID string              `json:"clientID"`
	Secret   secret.Text         `json:"secret"`
	Scopes   []string            `json:"scopes"`   // to ask for beside the usual ones
	Claim    string              `json:"claim"`    // where the server lists someone's groups; empty: groups
	Roles    map[string][]string `json:"roles"`    // for each role, the groups there whose people get it
	Newcomer string              `json:"newcomer"` // the role of anyone in none of those groups; empty: they stay out
}

// Key lets a script or another app in, without a sign-in.
type Key struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	May  string    `json:"may"` // MayLook or MayAct
	Made time.Time `json:"made"`
	Hash string    `json:"-"`
}

// defaultSignIn lets newcomers only look.
func defaultSignIn() SignIn { return SignIn{SSO: SSO{Newcomer: MayLook}} }

// Owner is the first person: an admin with a password.
func Owner(name, hash string) Person {
	return Person{ID: NewID(), Name: name, May: MayAll, Hash: hash, Made: time.Now().UTC()}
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

// Role says what someone may do, and whether that follows the sign-in server. theirs are
// the groups they have there. Of the roles those map to, the strongest wins; without any,
// someone who had such a role is a newcomer again, and everyone else keeps the role a
// person gave them. So does whoever has a password here: it must open the same doors as
// the sign-in server does.
func (s SignIn) Role(p Person, theirs []string) (role string, linked bool) {
	if p.Hash != "" || p.Issuer == "" {
		return p.May, false
	}
	for _, r := range slices.Backward(roles) {
		if anyOf(s.SSO.Roles[r], theirs) {
			return r, true
		}
	}
	if p.Linked || p.May == "" {
		return s.SSO.Newcomer, false
	}
	return p.May, false
}

// anyOf says whether someone in the groups theirs is in one of ours, in capitals or not.
func anyOf(ours, theirs []string) bool {
	return slices.ContainsFunc(ours, func(o string) bool {
		return slices.ContainsFunc(theirs, func(t string) bool { return t != "" && strings.EqualFold(strings.TrimSpace(o), t) })
	})
}

// May says what someone may do right now, or nothing when they may not come in. theirs is
// nil for someone who came in with a password.
func (s SignIn) May(p Person, theirs []string) string {
	through := theirs != nil || p.Hash == "" && p.Issuer != ""
	if p.Off || through && (!s.SSO.On || p.Issuer != s.SSO.Issuer) {
		return ""
	}
	role, _ := s.Role(p, theirs)
	return role
}

// Admit writes down who came in through the sign-in server: a new person, or an old one
// whose name or role is another now. Someone who has a password here under the same name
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
	p.May, p.Linked = s.Role(p, theirs)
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
	names := map[string]bool{}
	admin := false
	for _, p := range s.People {
		f.say(p.Name == "", "Each user needs a username.")
		f.oneOf("The role of "+p.Name, p.May, roles...)
		if p.Hash == "" && p.Issuer != "" {
			continue
		}
		name := strings.ToLower(p.Name)
		f.say(names[name], "The username %s is already in use.", p.Name)
		f.say(p.Hash == "", "%s needs a password.", p.Name)
		names[name] = true
		admin = admin || s.May(p, nil) == MayAll
	}
	f.say(
		!s.Off && len(s.People) > 0 && !admin,
		"At least one user with a password needs full access, so that settings stay available when the identity provider is offline.",
	)
	s.SSO.problems(f)
	for _, k := range s.Keys {
		f.say(k.Name == "", "Each API key needs a name.")
		f.oneOf("What the key "+k.Name+" may do", k.May, MayLook, MayAct)
	}
}

func (s SSO) problems(f *findings) {
	f.oneOf("The default role", s.Newcomer, append([]string{""}, roles...)...)
	for role := range s.Roles {
		f.oneOf("A role that groups map to", role, roles...)
	}
	if !s.On {
		return
	}
	f.say(!isPage(s.Issuer), "Single sign-on needs an issuer URL that starts with https://.")
	f.say(s.ClientID == "", "Single sign-on needs a client ID.")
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
		p.Linked = was.Linked && p.May == was.May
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
