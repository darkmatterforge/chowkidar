// Package web serves the pages and the answers they ask for.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/script"
	"chowkidar/internal/settings"
	"chowkidar/internal/sso"
	"chowkidar/internal/store"
	"chowkidar/internal/tell"
	"chowkidar/internal/update"
	"chowkidar/internal/watch"
)

// Release is a published version of Chowkidar.
type Release struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// Parts are the pieces of Chowkidar the pages show and steer.
type Parts struct {
	Settings *settings.Keeper
	File     *store.Store
	Watcher  *watch.Watcher
	Outside  *probe.Outside
	Voice    *tell.Runner
	Updates  *update.Updater
	Web      *http.Client
	Log      *slog.Logger
	Version  string
	Pages    fs.FS
	Newer    func() *Release // of Chowkidar itself, or nil when this is the newest
	Begins   time.Time       // when it starts looking, for someone who made it wait after starting up
	// WatchOnly says that nothing is done or sent by itself, for the dashboard to show.
	WatchOnly bool
	// TryHost connects to a host as it is typed in a form.
	TryHost func(ctx context.Context, h settings.Host) (apps int, err error)
	// TryScript runs a script with DRY_RUN=1 for one container, which may be made up.
	TryScript func(ctx context.Context, a rules.App, text string) (script.Result, error)
	// TryRegistry signs in to a registry.
	TryRegistry func(ctx context.Context, r settings.Registry) error
}

// Server answers the browser.
type Server struct {
	settings *settings.Keeper
	file     *store.Store
	parts    Parts
	who      *sessions
	guesses  guesses
	sso      *sso.Client
	began    time.Time
}

// New returns the server, with everyone who was signed in still signed in.
func New(ctx context.Context, p Parts) (*Server, error) {
	s := &Server{
		settings: p.Settings,
		file:     p.File,
		parts:    p,
		who:      &sessions{In: map[string]session{}},
		sso:      &sso.Client{Web: p.Web},
		began:    time.Now(),
	}
	_, err := p.File.State(ctx, sessionKey, &s.who.In)
	return s, err
}

// refusal is an answer that says no, in words for a person.
type refusal struct {
	code int
	Say  []string `json:"problems"`
}

func (r refusal) Error() string { return strings.Join(r.Say, " ") }

func refuse(code int, say ...string) error { return refusal{code, say} }

type handler func(http.ResponseWriter, *http.Request) error

// Handler returns everything the server answers to.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	open := func(pattern string, h handler) { mux.Handle(pattern, s.wrap(h)) }
	// guarded answers whoever may do one of these things; people also shuts out keys.
	guarded := func(pattern string, h handler, enough ...string) {
		open(pattern, func(w http.ResponseWriter, r *http.Request) error {
			switch v := s.visitor(r); {
			case v.May == "":
				return refuse(http.StatusUnauthorized, "Sign in to continue.")
			case !slices.Contains(enough, v.May):
				return refuse(http.StatusForbidden, "You don't have permission to do this.")
			}
			return h(w, r)
		})
	}
	closed := func(pattern string, h handler) { guarded(pattern, h, settings.MayAll) }
	acts := func(pattern string, h handler) { guarded(pattern, h, settings.MayAll, settings.MayAct) }
	looks := func(pattern string, h handler) {
		guarded(pattern, h, settings.MayAll, settings.MayAct, settings.MayLook)
	}
	people := func(pattern string, h handler) {
		looks(pattern, func(w http.ResponseWriter, r *http.Request) error {
			if s.visitor(r).Key {
				return refuse(http.StatusForbidden, "This API key doesn't have permission to do this.")
			}
			return h(w, r)
		})
	}
	open("GET /api/health", s.health)
	open("GET /api/hello", s.hello)
	open("POST /api/sign-in", s.signIn)
	open("POST /api/sign-out", s.signOut)
	open("GET "+ssoStart, s.ssoSend)
	open("GET "+ssoBack, s.ssoWelcome)
	open("GET /beat/{token}", s.beat)
	open("POST /beat/{token}", s.beat)

	looks("GET /api/apps", s.apps)
	looks("GET /api/uptime", s.uptime)
	looks("GET /api/metrics", s.metrics)
	looks("GET /api/history", s.history)
	looks("GET /api/alerts", s.alerts)
	people("POST /api/alerts", s.bell)
	people("GET /api/settings", s.getSettings)
	closed("PUT /api/settings", s.putSettings)
	people("POST /api/password", s.password)
	closed("POST /api/keys", s.makeKey)
	acts("POST /api/act", s.act)
	acts("POST /api/pause", s.pause)
	acts("POST /api/look", s.look)
	acts("POST /api/update", s.update)
	closed("POST /api/try/check", s.tryCheck)
	closed("POST /api/try/agent", s.tryAgent)
	closed("POST /api/try/host", s.tryHost)
	closed("POST /api/try/script", s.tryScript)
	closed("POST /api/try/registry", s.tryRegistry)
	closed("DELETE /api/history", s.clearHistory)
	closed("GET /api/backup", s.backup)
	mux.HandleFunc("GET /", s.page)
	return guard(mux)
}

// guard sets what every answer carries, and refuses changes that another site sends.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set(
			"Content-Security-Policy",
			"default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
		)
		if from := r.Header.Get("Origin"); from != "" && r.Method != http.MethodGet && !strings.HasPrefix(r.URL.Path, "/beat/") {
			if u, err := url.Parse(from); err != nil || u.Host != r.Host {
				http.Error(w, "Requests from other sites aren't allowed.", http.StatusForbidden)
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) wrap(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		err := h(w, r)
		if err == nil {
			return
		}
		var no refusal
		var bad settings.Invalid
		switch {
		case errors.As(err, &no):
		case errors.As(err, &bad):
			no = refusal{http.StatusBadRequest, bad}
		case errors.Is(err, store.ErrStale), errors.Is(err, rules.ErrBusy):
			no = refusal{http.StatusConflict, []string{sentence(err)}}
		case errors.Is(err, watch.ErrNoApp):
			no = refusal{http.StatusNotFound, []string{sentence(err)}}
		case errors.Is(err, context.Canceled):
			return
		default:
			s.parts.Log.Error("could not answer", "path", r.URL.Path, "err", err)
			no = refusal{http.StatusInternalServerError, []string{"An internal error occurred. See the log for details."}}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(no.code)
		_ = json.NewEncoder(w).Encode(no)
	})
}

func sentence(err error) string {
	t := err.Error()
	return strings.ToUpper(t[:1]) + t[1:] + "."
}

func read(r *http.Request, into any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		if errors.Is(err, io.EOF) {
			return refuse(http.StatusBadRequest, "The request is empty.")
		}
		return refuse(http.StatusBadRequest, fmt.Sprintf("The request is invalid: %v.", err))
	}
	return nil
}

func answer(w http.ResponseWriter, v any) error {
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(v)
}

// page serves a file, or the one page for every address of the app itself, so that a
// refresh comes back to where it was.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if info, err := fs.Stat(s.parts.Pages, name); name == "" || err != nil || info.IsDir() {
		if strings.HasPrefix(name, "api/") || path.Ext(name) != "" && !strings.HasPrefix(name, "apps/") {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, s.parts.Pages, name)
}
