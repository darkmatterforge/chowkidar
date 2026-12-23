package web

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/update"
)

const tryLimit = 30 * time.Second

func (s *Server) health(w http.ResponseWriter, _ *http.Request) error {
	return answer(w, map[string]string{"status": "ok"})
}

// hello tells the page what to show first.
func (s *Server) hello(w http.ResponseWriter, r *http.Request) error {
	set := s.settings.Get()
	return answer(w, map[string]any{
		"version": s.parts.Version, "signedIn": s.signedIn(r), "first": !set.SignIn.Off && set.SignIn.User == "", "open": set.SignIn.Off, "look": set.Look,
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
	Doing   bool              `json:"doing"`
	Address string            `json:"address"`
}

func when(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (s *Server) apps(w http.ResponseWriter, _ *http.Request) error {
	set := s.settings.Get()
	list, lost := s.parts.Watcher.Snapshot()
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
		}
		if a.Check != "" {
			v.State, v.Tries, v.Next, v.Since = a.Record.State, a.Record.Tries, when(a.Record.WaitUntil), when(a.Record.FailingSince)
			v.Why = or(a.Record.Why, v.Why)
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
		v.Doing = doing != nil && doing.App == a.App
		out = append(out, v)
	}
	return answer(w, map[string]any{"apps": out, "lost": lost, "now": time.Now(), "looked": when(looked), "trouble": s.parts.Voice.Trouble()})
}

// uptime answers with [host, app, since, until, mood] rows, which stay small.
func (s *Server) uptime(w http.ResponseWriter, r *http.Request) error {
	hours, err := strconv.Atoi(or(r.URL.Query().Get("hours"), "168"))
	if err != nil || hours < 1 || hours > 24*366 {
		return refuse(http.StatusBadRequest, "Ask for between 1 hour and a year.")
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
		out[i] = entryView{e.ID, e.At, e.App.Host, e.App.Name, e.Check, e.Kind, e.Action, e.Try, e.Why}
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
	beats := map[string]string{}
	base := or(set.Server.WebAddress, map[bool]string{true: "https://", false: "http://"}[secure(r)]+r.Host)
	for _, c := range set.Checks {
		if c.Kind == "heartbeat" {
			beats[c.ID] = base + "/beat/" + c.Target.Beat.Reveal()
		}
	}
	return answer(w, map[string]any{"settings": set, "version": s.settings.Version(), "beats": beats, "kinds": probe.Kinds()})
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
	err := s.settings.Change(r.Context(), func(n *settings.Settings) error {
		in.Settings.KeepSecrets(*n)
		*n = in.Settings
		return nil
	})
	if err != nil {
		return err
	}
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
	if in.Action == "check" {
		s.parts.Outside.Again(in.App)
		return answer(w, map[string]bool{"ok": true})
	}
	if !slices.Contains([]string{"restart", "start", "stop"}, in.Action) || in.Host == settings.Outside {
		return refuse(http.StatusBadRequest, "That can't be done to it.")
	}
	if err := s.parts.Watcher.Press(r.Context(), rules.App{Host: in.Host, Name: in.App}, in.Action, or(s.settings.Get().SignIn.User, "someone")); err != nil {
		return err
	}
	return answer(w, map[string]bool{"ok": true})
}

// pause holds or releases one app, or a whole check.
func (s *Server) pause(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		target
		Check string
		On    bool
	}
	if err := read(r, &in); err != nil {
		return err
	}
	err := s.settings.Change(r.Context(), func(n *settings.Settings) error {
		if in.Check != "" {
			i := slices.IndexFunc(n.Checks, func(c settings.Check) bool { return c.ID == in.Check })
			if i < 0 {
				return refuse(http.StatusNotFound, "That check isn't there any more.")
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
	return answer(w, map[string]bool{"ok": true})
}

func (s *Server) look(w http.ResponseWriter, _ *http.Request) error {
	s.parts.Updates.LookNow()
	return answer(w, map[string]bool{"ok": true})
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		target
		Image string
	}
	if err := read(r, &in); err != nil {
		return err
	}
	if err := s.parts.Updates.Install(rules.App{Host: in.Host, Name: in.App}, in.Image); err != nil {
		return refuse(http.StatusNotFound, sentence(err))
	}
	return answer(w, map[string]bool{"ok": true})
}

// trial is what trying something out gave.
type trial struct {
	OK    bool         `json:"ok"`
	Why   string       `json:"why"`
	Facts []probe.Fact `json:"facts"`
}

func (s *Server) tryCheck(w http.ResponseWriter, r *http.Request) error {
	var c settings.Check
	if err := read(r, &c); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), tryLimit)
	defer cancel()
	set := s.settings.Get()
	c.Off = false
	if c.Kind == "" {
		list, _ := s.parts.Watcher.Snapshot()
		found := c.Finds(list)
		facts := []probe.Fact{{Name: "Containers found", Value: strconv.Itoa(len(found))}}
		for _, a := range found[:min(len(found), 20)] {
			facts = append(facts, probe.Fact{Name: a.App.Name, Value: a.Reading.Why})
		}
		return answer(w, trial{OK: len(found) > 0, Why: map[bool]string{true: "", false: "It finds no containers now."}[len(found) > 0], Facts: facts})
	}
	set.Checks = []settings.Check{c}
	a := probe.Ask(ctx, set.Probes()[0].Target, s.parts.Web)
	return answer(w, trial{a.Healthy, a.Why, a.Facts})
}

func (s *Server) tryAgent(w http.ResponseWriter, r *http.Request) error {
	var a settings.Agent
	if err := read(r, &a); err != nil {
		return err
	}
	set := settings.Settings{Agents: []settings.Agent{a}}
	set.KeepSecrets(s.settings.Get())
	out := trial{OK: true}
	if err := s.parts.Voice.Test(r.Context(), set.Agents[0]); err != nil {
		out = trial{Why: err.Error()}
	}
	return answer(w, out)
}

func (s *Server) tryHost(w http.ResponseWriter, r *http.Request) error {
	var h settings.Host
	if err := read(r, &h); err != nil {
		return err
	}
	set := settings.Settings{Hosts: []settings.Host{h}}
	set.KeepSecrets(s.settings.Get())
	ctx, cancel := context.WithTimeout(r.Context(), tryLimit)
	defer cancel()
	began := time.Now()
	n, err := s.parts.TryHost(ctx, set.Hosts[0])
	if err != nil {
		return answer(w, trial{Why: err.Error()})
	}
	return answer(w, trial{OK: true, Facts: []probe.Fact{{Name: "Containers", Value: strconv.Itoa(n)}, {Name: "Answered in", Value: strconv.FormatInt(time.Since(began).Milliseconds(), 10) + " ms"}}})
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
