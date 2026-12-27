package web

import (
	"cmp"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/sso"
)

const (
	ticketCookie = "chowkidar-ticket"
	ssoPath      = "/api/sso"
	ssoStart     = ssoPath + "/start"
	ssoBack      = ssoPath + "/back"
)

// base is the address people reach Chowkidar at.
func (s *Server) base(r *http.Request) string {
	return strings.TrimRight(
		cmp.Or(s.settings.Get().Server.WebAddress, map[bool]string{true: "https://", false: "http://"}[secure(r)]+r.Host),
		"/",
	)
}

func (s *Server) ssoServer(r *http.Request) sso.Server {
	set := s.settings.Get().SignIn.SSO
	return sso.Server{
		Issuer: set.Issuer,
		ID:     set.ClientID,
		Secret: set.Secret.Reveal(),
		Back:   s.base(r) + ssoBack,
		Scopes: set.Scopes,
		Claim:  set.GroupsClaim(),
	}
}

// ssoSend sends the browser to the sign-in server.
func (s *Server) ssoSend(w http.ResponseWriter, r *http.Request) error {
	set := s.settings.Get().SignIn
	if !set.SSO.On || len(set.People) == 0 {
		return refuse(http.StatusNotFound, "Single sign-on isn't configured.")
	}
	// The answer comes to the web address, so the cookie must be made there too.
	if u, err := url.Parse(s.base(r)); err == nil && u.Host != r.Host && r.URL.Query().Get("moved") == "" {
		q := r.URL.Query()
		q.Set("moved", "1")
		http.Redirect(w, r, s.base(r)+ssoStart+"?"+q.Encode(), http.StatusFound)
		return nil
	}
	ticket, address, err := s.sso.Send(r.Context(), s.ssoServer(r), local(r.URL.Query().Get("to")))
	if err != nil {
		s.parts.Log.Warn("SINGLE SIGN-ON failed", "why", err)
		return s.ssoSorry(w, "The identity provider isn't responding. See the log for details.")
	}
	http.SetCookie(
		w,
		&http.Cookie{
			Name:     ticketCookie,
			Value:    ticket,
			Path:     ssoPath,
			MaxAge:   600,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure(r),
		},
	)
	http.Redirect(w, r, address, http.StatusFound)
	return nil
}

// ssoWelcome is where the sign-in server sends people back to.
func (s *Server) ssoWelcome(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	c, err := r.Cookie(ticketCookie)
	if err != nil || !same(c.Value, q.Get("state")) {
		return s.ssoSorry(w, "This sign-in was started in another browser. Please try again.")
	}
	http.SetCookie(
		w,
		&http.Cookie{Name: ticketCookie, Path: ssoPath, MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)},
	)
	if q.Get("error") != "" {
		return s.ssoSorry(w, "The identity provider denied the sign-in.")
	}
	who, to, err := s.sso.Welcome(r.Context(), c.Value, q.Get("code"))
	if err != nil {
		s.parts.Log.Warn("SINGLE SIGN-ON failed", "why", err)
		if errors.Is(err, sso.ErrLost) {
			return s.ssoSorry(w, sentence(err))
		}
		return s.ssoSorry(w, "Sign-in failed. See the log for details.")
	}
	p, err := s.newcomer(r, who)
	if err != nil {
		return err
	}
	if p.ID == "" {
		s.parts.Log.Warn("SINGLE SIGN-ON refused", "name", who.Name, "groups", strings.Join(who.Groups, ", "))
		return s.ssoSorry(w, "You're signed in as "+who.Name+", but this account doesn't have access to Chowkidar. Contact your administrator.")
	}
	if err := s.admit(w, r, true, theirStay, session{Person: p.ID, Theirs: append([]string{}, who.Groups...)}); err != nil {
		return err
	}
	s.parts.Log.Info("SIGNED IN", "name", p.Name, "with", "single sign-on")
	return s.ssoPage(w, http.StatusOK, "Signed in", "", to)
}

// newcomer finds who came in, and makes their account when it is the first time. It gives
// nobody when they may not come in.
func (s *Server) newcomer(r *http.Request, who sso.Person) (settings.Person, error) {
	in := s.settings.Get().SignIn
	was, known := in.BySubject(who.Issuer, who.Subject)
	p := settings.Person{Name: who.Name, Issuer: who.Issuer, Subject: who.Subject}
	// tried on a copy first, because most of the time nothing has changed
	in.People = slices.Clone(in.People)
	is, may := in.Admit(p, who.Groups)
	switch {
	case may == "":
		return settings.Person{}, nil
	case known && is == was:
		return is, nil
	}
	err := s.settings.Change(r.Context(), func(n *settings.Settings) error {
		is, may = n.SignIn.Admit(p, who.Groups)
		if may == "" {
			return refuse(http.StatusForbidden, "Your access has been removed.")
		}
		return nil
	})
	switch {
	case err != nil:
	case is.Hash != "":
		s.parts.Log.Info("COMBINED with the account that has a password", "name", is.Name)
	case !known:
		s.parts.Log.Info("NEW PERSON", "name", is.Name, "may", may)
	}
	return is, err
}

// local keeps an address on this site.
func local(to string) string {
	u, err := url.Parse(to)
	if err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") ||
		strings.Contains(to, "\\") {
		return "/"
	}
	return to
}

func (s *Server) ssoSorry(w http.ResponseWriter, why string) error {
	return s.ssoPage(w, http.StatusForbidden, why, "Back to sign-in", "/")
}

var ssoTemplate = template.Must(
	template.New("").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width">
{{if not .Link}}<meta http-equiv="refresh" content="0;url={{.To}}">{{end}}<title>Chowkidar</title>
<style>:root{color-scheme:light dark}body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:20vh auto;padding:0 1.5rem}</style>
<p>{{.Say}}</p><p><a href="{{.To}}">{{if .Link}}{{.Link}}{{else}}Go on{{end}}</a></p></html>`),
)

// ssoPage is a page of its own and not a redirect: the browser sends the new cookie only
// from a page of this site.
func (s *Server) ssoPage(w http.ResponseWriter, code int, say, link, to string) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	return ssoTemplate.Execute(w, map[string]string{"Say": say, "Link": link, "To": to})
}

// makeKey makes a key for a script or another app. It is shown this once.
func (s *Server) makeKey(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Name, May string }
	if err := read(r, &in); err != nil {
		return err
	}
	key := "chowkidar_" + secret.New().Reveal()
	err := s.settings.Change(r.Context(), func(n *settings.Settings) error {
		n.SignIn.Keys = append(
			n.SignIn.Keys,
			settings.Key{ID: settings.NewID(), Name: strings.TrimSpace(in.Name), May: in.May, Made: time.Now().UTC(), Hash: hashed(key)},
		)
		return nil
	})
	if err != nil {
		return err
	}
	return answer(w, map[string]string{"key": key})
}
