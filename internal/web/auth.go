package web

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
)

const everything = "everything" // what a person who is signed in may do

const (
	cookie     = "chowkidar"
	shortStay  = 12 * time.Hour
	longStay   = 30 * 24 * time.Hour
	fewest     = 8 // characters in a password
	guesses    = 5 // wrong ones in a row before a pause
	guessPause = time.Minute
	sessionKey = "signed-in"
)

// sessions remembers who is signed in, by the hash of their cookie, so the file alone
// lets nobody in.
type sessions struct {
	mu    sync.Mutex
	In    map[string]session
	wrong int
	open  time.Time // when guessing is allowed again
}

// session is one browser that is signed in.
type session struct {
	Until time.Time
	Name  string
	Is    []string // through single sign-on: what the person can be listed by
}

// same compares without telling how much of it was right.
func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func hashed(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// visitor says who is asking, and what they may do. A person who is signed in may do
// everything; a key only looks, or acts as well.
func (s *Server) visitor(r *http.Request) (name, may string) {
	set := s.settings.Get().SignIn
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		for _, k := range set.Keys {
			if same(k.Hash, hashed(token)) {
				return "the key " + k.Name, k.May
			}
		}
	}
	if set.Off {
		return or(set.User, "someone"), everything
	}
	c, err := r.Cookie(cookie)
	if err != nil || set.User == "" {
		return "", ""
	}
	s.who.mu.Lock()
	defer s.who.mu.Unlock()
	in, ok := s.who.In[hashed(c.Value)]
	if !ok || !time.Now().Before(in.Until) || in.Is != nil && !set.SSO.Allows(in.Is) {
		return "", ""
	}
	return in.Name, everything
}

func (s *Server) signedIn(r *http.Request) bool {
	_, may := s.visitor(r)
	return may == everything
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
	s.who.mu.Lock()
	wait := time.Until(s.who.open)
	s.who.mu.Unlock()
	if wait > 0 {
		return refuse(http.StatusTooManyRequests, "Too many wrong passwords. Try again in a minute.")
	}
	set := s.settings.Get().SignIn
	if set.User == "" {
		if err := s.setPassword(r, in.User, in.Password); err != nil {
			return err
		}
		if err := s.setZone(r, in.Zone); err != nil {
			return err
		}
		return s.enter(w, r, in.Stay)
	}
	// The password is checked even for a wrong name, so both take as long.
	wrong := bcrypt.CompareHashAndPassword([]byte(set.Hash.Reveal()), []byte(in.Password))
	s.who.mu.Lock()
	if wrong != nil || in.User != set.User {
		if s.who.wrong++; s.who.wrong >= guesses {
			s.who.wrong, s.who.open = 0, time.Now().Add(guessPause)
		}
		s.who.mu.Unlock()
		return refuse(http.StatusUnauthorized, "That name and password don't go together.")
	}
	s.who.wrong = 0
	s.who.mu.Unlock()
	return s.enter(w, r, in.Stay)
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

func (s *Server) setPassword(r *http.Request, user, password string) error {
	if user == "" || len(password) < fewest {
		return refuse(http.StatusBadRequest, "Choose a name, and a password of at least 8 characters.")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		return refuse(http.StatusBadRequest, "That password is too long. Use at most 72 characters.")
	}
	if err != nil {
		return err
	}
	return s.settings.Change(r.Context(), func(n *settings.Settings) error {
		n.SignIn.Off, n.SignIn.User, n.SignIn.Hash = false, user, secret.Text(hash)
		return nil
	})
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request, stay bool) error {
	if err := s.admit(w, r, stay, session{Name: s.settings.Get().SignIn.User}); err != nil {
		return err
	}
	return answer(w, map[string]bool{"ok": true})
}

// admit remembers a browser that signed in, and gives it its cookie.
func (s *Server) admit(w http.ResponseWriter, r *http.Request, stay bool, in session) error {
	token, length := secret.New().Reveal(), shortStay
	c := &http.Cookie{Name: cookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secure(r)}
	if stay {
		length = longStay
		c.MaxAge = int(longStay.Seconds())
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

// password changes it, which signs everyone else out.
func (s *Server) password(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Now, Next string }
	if err := read(r, &in); err != nil {
		return err
	}
	set := s.settings.Get().SignIn
	if set.User != "" && bcrypt.CompareHashAndPassword([]byte(set.Hash.Reveal()), []byte(in.Now)) != nil {
		return refuse(http.StatusForbidden, "That isn't your current password.")
	}
	if err := s.setPassword(r, or(set.User, "admin"), in.Next); err != nil {
		return err
	}
	s.who.mu.Lock()
	s.who.In = map[string]session{}
	s.who.mu.Unlock()
	return s.enter(w, r, false)
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
