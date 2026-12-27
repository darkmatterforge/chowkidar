package web

import (
	"cmp"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"chowkidar/internal/maintenance"
	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/update"
	"chowkidar/internal/watch"
)

const (
	mostHours   = 24 * 366
	chartPoints = 90
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) error {
	return answer(w, map[string]any{"status": "ok", "version": s.parts.Version, "since": s.began})
}

// me is the person who looks at the page.
type me struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	May      string `json:"may"`
	Password bool   `json:"password"` // they have one here, which they can change
}

// hello tells the page what to show first.
func (s *Server) hello(w http.ResponseWriter, r *http.Request) error {
	set, button, v := s.settings.Get(), "", s.visitor(r)
	if set.SignIn.SSO.On {
		button = cmp.Or(set.SignIn.SSO.Name, "single sign-on")
	}
	var who *me
	if v.May != "" && !v.Key {
		p, ok := set.SignIn.Person(v.ID)
		who = &me{ID: v.ID, Name: v.Name, May: v.May, Password: ok && p.Hash != ""}
	}
	return answer(w, map[string]any{
		"version": s.parts.Version, "newer": s.parts.Newer(), "me": who, "first": !set.SignIn.Off && len(set.SignIn.People) == 0,
		"open": set.SignIn.Off, "look": set.Look, "sso": button,
	})
}

// appView is one app as the dashboard shows it.
type appView struct {
	Host    string            `json:"host"`
	Name    string            `json:"name"`
	Kind    string            `json:"kind"`
	Group   string            `json:"group"`
	Check   string            `json:"check"`
	State   rules.State       `json:"state"` // empty: no check covers it
	Result  rules.Result      `json:"result"`
	Why     string            `json:"why"`
	Held    string            `json:"held"`
	Alone   bool              `json:"alone"` // paused by itself, not with its check
	Tries   int               `json:"tries"`
	Next    *time.Time        `json:"next"`
	Since   *time.Time        `json:"since"`
	Image   string            `json:"image"`
	Labels  map[string]string `json:"labels"`
	Facts   []probe.Fact      `json:"facts"`
	Update  *update.App       `json:"update"`
	Doing   *doingView        `json:"doing"` // the update under way
	Address string            `json:"address"`
	Keeper  string            `json:"keeper"` // another tool that sets its version
	Cannot  []string          `json:"cannot"` // actions that can't be done to it
}

// doingView says which version is going in, and how many health checks it has passed.
type doingView struct {
	To     string `json:"to"`
	Passed int    `json:"passed"`
	Of     int    `json:"of"`
}

func when(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Server) apps(w http.ResponseWriter, _ *http.Request) error {
	set := s.settings.Get()
	list, reached := s.parts.Watcher.Snapshot()
	updates, doing, looked := s.parts.Updates.Apps()
	answers := s.parts.Outside.Answers()
	checks := map[string]settings.Check{}
	for _, c := range set.Checks {
		checks[c.ID] = c
	}
	out := make([]appView, 0, len(list))
	for _, a := range list {
		c := checks[a.Check]
		v := appView{
			Host: a.App.Host, Name: a.App.Name, Kind: c.Kind, Group: set.GroupOf(a.App, a.Facts, a.Check), Check: a.Check, Result: a.Reading.Result, Why: a.Reading.Why,
			Held: a.Held, Alone: slices.Contains(set.PausedApps, settings.App(a.App)), Image: a.Facts.Image, Labels: a.Facts.Labels, Address: c.Target.Address,
			Keeper: a.Facts.Keeper, Cannot: a.Facts.Cannot,
		}
		if a.Check != "" {
			v.State, v.Tries, v.Next, v.Since = a.Record.State, a.Record.Tries, when(a.Record.WaitUntil), when(a.Record.FailingSince)
			v.Why = cmp.Or(a.Record.Why, v.Why)
		}
		if a.App.Host == settings.Outside {
			v.Facts = answers[a.App.Name].Facts
			if c.Group == "" {
				v.Group = ""
			}
		}
		if u, ok := updates[a.App.Host+"/"+a.App.Name]; ok {
			v.Update = &u
		}
		if doing != nil && doing.App == a.App {
			v.Doing = &doingView{To: doing.To, Passed: doing.Passed, Of: update.Enough}
		}
		out = append(out, v)
	}
	lost := map[string]bool{}
	for _, h := range set.Hosts {
		if r, ok := reached[h.ID]; ok && !h.Off {
			lost[h.ID] = r.Lost
			out = append(out, hostView(h, r))
		}
	}
	trouble, _ := s.parts.Voice.Trouble()
	return answer(
		w,
		map[string]any{
			"apps":      out,
			"version":   s.parts.Version,
			"lost":      lost,
			"now":       time.Now(),
			"looked":    when(looked),
			"begins":    when(s.parts.Begins),
			"windows":   windowsNow(set, time.Now()),
			"trouble":   trouble,
			"watchOnly": s.parts.WatchOnly,
			"sent":      s.parts.Voice.Sent(),
		},
	)
}

// hostView shows a host as one more row. It has no name of its own among the apps.
func hostView(h settings.Host, r watch.Reach) appView {
	v := appView{Host: h.ID, Kind: cmp.Or(h.Kind, "docker"), State: rules.Healthy, Result: rules.Good, Address: h.Address, Held: r.Held}
	switch {
	case r.Held != "":
		v.State = rules.Paused
	case r.Lost:
		v.State, v.Result, v.Why, v.Since = rules.Failing, rules.CantTell, r.Why, when(r.Since)
	}
	return v
}

type windowView struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	All    bool     `json:"all"`
	Hosts  []string `json:"hosts"`
	Checks []string `json:"checks"`
}

// windowsNow lists the maintenance windows that are open, for the banner.
func windowsNow(set settings.Settings, now time.Time) []windowView {
	out := []windowView{}
	for _, w := range maintenance.Open(set.Windows, now) {
		out = append(out, windowView{w.ID, w.Title, w.Everything, w.DockerHostIDs, w.JobIDs})
	}
	return out
}

// uptime answers with [host, app, since, until, mood] rows, which stay small.
func (s *Server) uptime(w http.ResponseWriter, r *http.Request) error {
	hours, err := strconv.Atoi(cmp.Or(r.URL.Query().Get("hours"), "168"))
	if err != nil || hours < 1 || hours > mostHours {
		return refuse(http.StatusBadRequest, "The period must be between 1 hour and 1 year.")
	}
	spans, err := s.file.Spans(r.Context(), time.Now().Add(-time.Duration(hours)*time.Hour))
	if err != nil {
		return err
	}
	out := make([][5]any, len(spans))
	for i, sp := range spans {
		out[i] = [5]any{sp.App.Host, sp.App.Name, sp.Since.UnixMilli(), sp.Until.UnixMilli(), sp.Mood}
	}
	return answer(w, out)
}

type entryView struct {
	ID     int64      `json:"id"`
	At     time.Time  `json:"at"`
	Host   string     `json:"host"`
	App    string     `json:"app"`
	Check  string     `json:"check"`
	Kind   rules.Kind `json:"kind"`
	Action string     `json:"action"`
	Try    int        `json:"try"`
	Why    string     `json:"why"`
	Said   string     `json:"said"`
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit < 1 || limit > 5000 {
		limit = 200
	}
	p := store.Page{Before: before, Limit: limit}
	if q.Get("app") != "" {
		p.App = rules.App{Host: q.Get("host"), Name: q.Get("app")}
	}
	list, err := s.file.History(r.Context(), p)
	if err != nil {
		return err
	}
	out := make([]entryView, len(list))
	for i, e := range list {
		out[i] = entryView{e.ID, e.At, e.App.Host, e.App.Name, e.Check, e.Kind, e.Action, e.Try, e.Why, e.Said}
	}
	return answer(w, out)
}

func (s *Server) clearHistory(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.file.Prune(r.Context(), time.Now().Add(time.Hour)); err != nil {
		return err
	}
	return answer(w, map[string]bool{"ok": true})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) error {
	set := s.settings.Get()
	if s.visitor(r).May != settings.MayAll {
		return answer(
			w,
			map[string]any{
				"settings": set.ForViewers(),
				"version":  s.settings.Version(),
				"beats":    map[string]string{},
				"kinds":    probe.Kinds(),
				"ssoBack":  "",
			},
		)
	}
	set.SignIn.People = slices.Clone(set.SignIn.People)
	for i := range set.SignIn.People {
		if p := &set.SignIn.People[i]; p.Hash != "" {
			p.Password = secret.Mask // so the page knows there is one
		}
	}
	beats := map[string]string{}
	base := s.base(r)
	for _, c := range set.Checks {
		if c.Kind == "heartbeat" {
			beats[c.ID] = base + "/beat/" + c.Target.Beat.Reveal()
		}
	}
	return answer(
		w,
		map[string]any{"settings": set, "version": s.settings.Version(), "beats": beats, "kinds": probe.Kinds(), "ssoBack": base + ssoBack},
	)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Settings settings.Settings
		Version  int
	}
	if err := read(r, &in); err != nil {
		return err
	}
	if in.Version != s.settings.Version() {
		return store.ErrStale
	}
	reset, err := newPasswords(&in.Settings.SignIn)
	if err != nil {
		return err
	}
	err = s.settings.Change(r.Context(), func(n *settings.Settings) error {
		in.Settings.KeepSecrets(*n)
		*n = in.Settings
		return nil
	})
	if err != nil {
		return err
	}
	s.parts.Log.Info("SETTINGS changed", "by", s.visitor(r).Name)
	if err := s.signOutAll(r, reset...); err != nil {
		return err
	}
	s.parts.Watcher.LookNow()
	return s.getSettings(w, r)
}

type target struct {
	Host string `json:"host"`
	App  string `json:"app"`
}

func (s *Server) act(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		target
		Action string
	}
	if err := read(r, &in); err != nil {
		return err
	}
	who := s.visitor(r).Name
	if in.Action == "resume" {
		if err := s.parts.Watcher.Resume(r.Context(), rules.App{Host: in.Host, Name: in.App}, who); err != nil {
			return err
		}
		return answer(w, map[string]bool{"ok": true})
	}
	if in.Action == "check" { // no app means all of them
		s.parts.Outside.Again(in.App)
		s.parts.Watcher.Again(rules.App{Host: in.Host, Name: in.App})
		return answer(w, map[string]bool{"ok": true})
	}
	if !slices.Contains([]string{"restart", "start", "stop"}, in.Action) || in.Host == settings.Outside {
		return refuse(http.StatusBadRequest, "This action isn't available for this app.")
	}
	if err := s.parts.Watcher.Press(r.Context(), rules.App{Host: in.Host, Name: in.App}, in.Action, who); err != nil {
		return err
	}
	return answer(w, map[string]bool{"ok": true})
}

// pause holds or releases one app, a whole check, or an agent until some time.
func (s *Server) pause(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		target
		Check string
		Agent string
		Until *time.Time // for an agent; none resumes it
		On    bool
	}
	if err := read(r, &in); err != nil {
		return err
	}
	if in.Agent != "" {
		return s.pauseAgent(w, r, in.Agent, in.Until)
	}
	err := s.settings.Change(r.Context(), func(n *settings.Settings) error {
		if in.Check != "" {
			i := slices.IndexFunc(n.Checks, func(c settings.Check) bool { return c.ID == in.Check })
			if i < 0 {
				return refuse(http.StatusNotFound, "This check no longer exists.")
			}
			n.Checks[i].Paused = in.On
			return nil
		}
		a := settings.App{Host: in.Host, Name: in.App}
		n.PausedApps = slices.DeleteFunc(n.PausedApps, func(p settings.App) bool { return p == a })
		if in.On {
			n.PausedApps = append(n.PausedApps, a)
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.parts.Watcher.LookNow()
	return answer(w, map[string]bool{"ok": true})
}

func (s *Server) pauseAgent(w http.ResponseWriter, r *http.Request, id string, until *time.Time) error {
	err := s.settings.Change(r.Context(), func(n *settings.Settings) error {
		i := slices.IndexFunc(n.Agents, func(a settings.Agent) bool { return a.ID == id })
		if i < 0 {
			return refuse(http.StatusNotFound, "This agent no longer exists.")
		}
		n.Agents[i].PausedUntil = until
		return nil
	})
	if err != nil {
		return err
	}
	if until == nil {
		s.parts.Voice.Resume(r.Context(), id)
	}
	return s.alerts(w, r)
}

func (s *Server) look(w http.ResponseWriter, _ *http.Request) error {
	s.parts.Updates.LookNow()
	return answer(w, map[string]bool{"ok": true})
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		target
		Image string
		Back  *int // go back to before this change, counted from the latest
		Skip  bool
	}
	if err := read(r, &in); err != nil {
		return err
	}
	a, err := rules.App{Host: in.Host, Name: in.App}, error(nil)
	switch up := s.parts.Updates; {
	case in.Skip:
		err = up.Skip(r.Context(), a)
	case in.Back != nil:
		err = up.Back(r.Context(), a, *in.Back)
	default:
		who := s.visitor(r).Name
		err = up.Install(a, in.Image, who)
	}
	if err != nil {
		return refuse(http.StatusNotFound, sentence(err))
	}
	return answer(w, map[string]bool{"ok": true})
}

// metrics answers with [time, first, second] rows for an app's charts.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) error {
	q, now := r.URL.Query(), time.Now()
	hours, err := strconv.Atoi(cmp.Or(q.Get("hours"), "168"))
	if err != nil || hours < 1 || hours > mostHours {
		return refuse(http.StatusBadRequest, "The period must be between 1 hour and 1 year.")
	}
	points, err := s.file.Points(
		r.Context(),
		rules.App{Host: q.Get("host"), Name: q.Get("app")},
		now.Add(-time.Duration(hours)*time.Hour),
		now,
		chartPoints,
	)
	if err != nil {
		return err
	}
	out := make([][3]float64, len(points))
	for i, p := range points {
		out[i] = [3]float64{float64(p.At.UnixMilli()), p.First, p.Second}
	}
	return answer(w, out)
}

// beat takes a job's signal. ?ok=0 says that it failed.
func (s *Server) beat(w http.ResponseWriter, r *http.Request) error {
	for _, c := range s.settings.Get().Checks {
		if c.Kind == "heartbeat" && c.Target.Beat != "" && same(c.Target.Beat.Reveal(), r.PathValue("token")) {
			if err := s.file.SaveState(r.Context(), probe.BeatKey(c.ID), probe.Beat{At: time.Now(), OK: r.URL.Query().Get("ok") != "0"}); err != nil {
				return err
			}
			s.parts.Outside.Again(c.Name)
			return answer(w, map[string]bool{"ok": true})
		}
	}
	return refuse(http.StatusNotFound, "No heartbeat has this address.")
}

// backup sends a copy of the whole file: settings, still sealed, and history.
func (s *Server) backup(w http.ResponseWriter, r *http.Request) error {
	dir, err := os.MkdirTemp("", "chowkidar-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	name := filepath.Join(dir, "chowkidar.db")
	if err := s.file.Copy(r.Context(), name); err != nil {
		return err
	}
	w.Header().Set("Content-Disposition", `attachment; filename="chowkidar-`+time.Now().Format(time.DateOnly)+`.db"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, name)
	return nil
}
