package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
)

const (
	cookie     = "chowkidar"
	shortStay  = 12 * time.Hour
	longStay   = 30 * 24 * time.Hour
	theirStay  = 7 * 24 * time.Hour // through single sign-on, so that server is asked again now and then
	fewest     = 8                  // characters in a password
	sessionKey = "signed-in"
)

// sessions remembers who is signed in, by the hash of their cookie, so the file alone
// lets nobody in.
type sessions struct {
	mu sync.Mutex
	In map[string]session
}

// session is one browser that is signed in.
type session struct {
	Until  time.Time
	Person string
	Theirs []string // the groups the person had at the sign-in server
}

// visitor is who is asking, and what they may do; nothing when nobody signed in.
type visitor struct {
	ID, Name, May string
	Key           bool // a script or another app, not a person
}

// same compares without telling how much of it was right.
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func hashed(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// visitor finds out who is asking. What a person may do is looked up every time, so a
// change of their group works at once.
func (s *Server) visitor(r *http.Request) visitor {
	set := s.settings.Get().SignIn
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		for _, k := range set.Keys {
			if same(k.Hash, hashed(token)) {
				return visitor{Name: "the key " + k.Name, May: k.May, Key: true}
			}
		}
	}
	if set.Off {
		return visitor{Name: "someone", May: settings.MayAll}
	}
	c, err := r.Cookie(cookie)
	if err != nil {
		return visitor{}
	}
	s.who.mu.Lock()
	in, ok := s.who.In[hashed(c.Value)]
	s.who.mu.Unlock()
	if !ok || !time.Now().Before(in.Until) {
		return visitor{}
	}
	p, ok := set.Person(in.Person)
	if !ok {
		return visitor{}
	}
	return visitor{ID: p.ID, Name: p.Name, May: set.May(p, in.Theirs)}
}

type login struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Stay     bool   `json:"stay"`
	Zone     string `json:"zone"` // the browser's time zone, for the schedules of a new install
}

// signIn lets someone in. The first time ever, it makes the account.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request) error {
	var in login
	if err := read(r, &in); err != nil {
		return err
	}
	from := caller(r)
	if s.guesses.tooMany(from, time.Now()) {
		return refuse(http.StatusTooManyRequests, "Too many wrong passwords. Try again in a minute.")
	}
	set := s.settings.Get().SignIn
	if len(set.People) == 0 {
		return s.firstPerson(w, r, in)
	}
	// A password is checked even for a wrong name, so both take as long.
	p, known := set.ByName(in.User)
	hash := p.Hash
	if !known {
		hash = nobody()
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || !known {
		s.guesses.wrong(from, time.Now())
		return refuse(http.StatusUnauthorized, "That name and password don't go together.")
	}
	s.guesses.right(from)
	if set.May(p, nil) == "" {
		return refuse(http.StatusForbidden, "Your account is turned off.")
	}
	return s.enter(w, r, in.Stay, p)
}

// nobody is the hash of a password nobody has.
var nobody = sync.OnceValue(func() string {
	hash, _ := bcrypt.GenerateFromPassword([]byte(secret.New().Reveal()), bcrypt.DefaultCost)
	return string(hash)
})

// firstPerson makes the first account, which may do everything.
func (s *Server) firstPerson(w http.ResponseWriter, r *http.Request, in login) error {
	name := strings.TrimSpace(in.User)
	if name == "" {
		return refuse(http.StatusBadRequest, "Choose a name.")
	}
	hash, err := hashOf(in.Password)
	if err != nil {
		return err
	}
	p := settings.Owner(name, hash)
	err = s.settings.Change(r.Context(), func(n *settings.Settings) error {
		if len(n.SignIn.People) > 0 {
			return refuse(http.StatusConflict, "Someone else made the first account just now.")
		}
		n.SignIn.Off, n.SignIn.People = false, []settings.Person{p}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.setZone(r, in.Zone); err != nil {
		return err
	}
	return s.enter(w, r, in.Stay, p)
}

// setZone makes schedules follow the person's own clock, unless a zone was set already.
func (s *Server) setZone(r *http.Request, zone string) error {
	if _, err := time.LoadLocation(zone); err != nil || zone == "" || s.settings.Get().Server.ScheduleZone != settings.Defaults().Server.ScheduleZone {
		return nil
	}
	return s.settings.Change(r.Context(), func(n *settings.Settings) error {
		n.Server.ScheduleZone = zone
		return nil
	})
}

// hashOf turns a new password into what is kept of it.
func hashOf(password string) (string, error) {
	if len(password) < fewest {
		return "", refuse(http.StatusBadRequest, "Choose a password of at least 8 characters.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return "", refuse(http.StatusBadRequest, "That password is too long. Use at most 72 characters.")
	}
	return string(hash), err
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request, stay bool, p settings.Person) error {
	length := shortStay
	if stay {
		length = longStay
	}
	if err := s.admit(w, r, stay, length, session{Person: p.ID}); err != nil {
		return err
	}
	s.parts.Log.Info("SIGNED IN", "name", p.Name)
	return answer(w, map[string]bool{"ok": true})
}

// admit remembers a browser that signed in, and gives it its cookie.
func (s *Server) admit(w http.ResponseWriter, r *http.Request, stay bool, length time.Duration, in session) error {
	token := secret.New().Reveal()
	c := &http.Cookie{Name: cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)}
	if stay {
		c.MaxAge = int(length.Seconds())
	}
	s.who.mu.Lock()
	defer s.who.mu.Unlock()
	now := time.Now()
	for k, old := range s.who.In {
		if now.After(old.Until) {
			delete(s.who.In, k)
		}
	}
	in.Until = now.Add(length)
	s.who.In[hashed(token)] = in
	if err := s.file.SaveState(r.Context(), sessionKey, s.who.In); err != nil {
		return err
	}
	http.SetCookie(w, c)
	return nil
}

// secure says whether the browser came over https, also through a proxy.
func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookie); err == nil {
		s.who.mu.Lock()
		delete(s.who.In, hashed(c.Value))
		err := s.file.SaveState(r.Context(), sessionKey, s.who.In)
		s.who.mu.Unlock()
		if err != nil {
			return err
		}
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)})
	return answer(w, map[string]bool{"ok": true})
}

// password changes the password of whoever asks, which signs them out everywhere else.
func (s *Server) password(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Now, Next string }
	if err := read(r, &in); err != nil {
		return err
	}
	me, ok := s.settings.Get().SignIn.Person(s.visitor(r).ID)
	if !ok || me.Issuer != "" {
		return refuse(http.StatusBadRequest, "You sign in without a password here.")
	}
	from := caller(r)
	if s.guesses.tooMany(from, time.Now()) {
		return refuse(http.StatusTooManyRequests, "Too many wrong passwords. Try again in a minute.")
	}
	if bcrypt.CompareHashAndPassword([]byte(me.Hash), []byte(in.Now)) != nil {
		s.guesses.wrong(from, time.Now())
		return refuse(http.StatusForbidden, "That isn't your current password.")
	}
	hash, err := hashOf(in.Next)
	if err != nil {
		return err
	}
	err = s.settings.Change(r.Context(), func(n *settings.Settings) error {
		for i := range n.SignIn.People {
			if n.SignIn.People[i].ID == me.ID {
				n.SignIn.People[i].Hash = hash
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.signOutAll(r, me.ID); err != nil {
		return err
	}
	return s.enter(w, r, false, me)
}

// signOutAll ends every session of some people.
func (s *Server) signOutAll(r *http.Request, ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	s.who.mu.Lock()
	defer s.who.mu.Unlock()
	maps.DeleteFunc(s.who.In, func(_ string, in session) bool { return slices.Contains(ids, in.Person) })
	return s.file.SaveState(r.Context(), sessionKey, s.who.In)
}

// newPasswords hashes the passwords an admin typed for others, and says whose they are.
func newPasswords(in *settings.SignIn) (whose []string, err error) {
	for i := range in.People {
		p := &in.People[i]
		if p.Password == "" || p.Password == secret.Mask {
			continue
		}
		if p.Hash, err = hashOf(p.Password.Reveal()); err != nil {
			return nil, err
		}
		whose = append(whose, p.ID)
	}
	return whose, nil
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
