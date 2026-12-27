package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"chowkidar/internal/docker"
	"chowkidar/internal/maintenance"
	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/script"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/tell"
	"chowkidar/internal/update"
	"chowkidar/internal/watch"
)

// fakeHost has one healthy app that a check covers and one that none does.
type fakeHost struct{}

func (fakeHost) ID() string                           { return "local" }
func (fakeHost) Pace() (time.Duration, time.Duration) { return time.Hour, time.Second }
func (fakeHost) Look(context.Context) (map[string]watch.Seen, error) {
	good := rules.Reading{Result: rules.Good, Why: "healthy"}
	return map[string]watch.Seen{
		"plex":  {Reading: good, Facts: rules.Facts{Image: "plex:1", Labels: map[string]string{"a": "b"}, Env: []string{"TOKEN=hush"}}},
		"spare": {Reading: good},
	}, nil
}

type fakeDoer struct{ did chan string }

func (d fakeDoer) Do(_ context.Context, a rules.App, _ rules.Facts, _ watch.Check, action string) (string, error) {
	d.did <- action + " " + a.Name
	return "", nil
}
func (fakeDoer) Judge(context.Context, rules.App, rules.Facts, watch.Check) rules.Reading {
	return rules.Reading{}
}

type rig struct {
	t      *testing.T
	url    string
	client *http.Client
	did    chan string
	keep   *settings.Keeper
	file   *store.Store
	out    *probe.Outside
	server *Server
	parts  Parts
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := t.Context()
	file, err := store.Open(ctx, filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	box, _ := secret.NewBox("test")
	keep, _, err := settings.Load(ctx, file, box)
	if err != nil {
		t.Fatal(err)
	}
	err = keep.Change(ctx, func(s *settings.Settings) error {
		c := settings.NewCheck("c1", "Media")
		c.Match.Names = []string{"plex"}
		beat := settings.NewCheck("c2", "Backup")
		beat.Kind, beat.Action, beat.Target.Beat = "heartbeat", "", "beat-token"
		s.Checks = []settings.Check{c, beat}
		s.Logins = []settings.Login{{ID: "l1", Name: "db", User: "me", Password: "hush"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := &rig{t: t, did: make(chan string, 9), keep: keep, file: file}
	r.out = probe.NewOutside(settings.Outside, func() []probe.Check { return keep.Get().Probes() }, http.DefaultClient, file)
	voice, err := tell.NewRunner(ctx, file, keep.Get, http.DefaultClient, quiet)
	if err != nil {
		t.Fatal(err)
	}
	up, err := update.New(ctx, file, keep.Get, voice.Say, nil, quiet)
	if err != nil {
		t.Fatal(err)
	}
	w := watch.New(file, fakeDoer{r.did}, func() watch.Setup { return keep.Get().Watch(time.Now()) }, quiet, voice.Hear, 1, fakeHost{})
	w.Pass(ctx, fakeHost{}, time.Second)
	r.parts = Parts{
		Settings: keep,
		File:     file,
		Watcher:  w,
		Outside:  r.out,
		Voice:    voice,
		Updates:  up,
		Web:      http.DefaultClient,
		Log:      quiet,
		Version:  "1.0",
		Newer:    func() *Release { return nil },
		Pages:    fstest.MapFS{"index.html": {Data: []byte("<title>page</title>")}, "app.js": {Data: []byte("js")}},
		TryHost: func(_ context.Context, h settings.Host) (int, error) {
			_, err := docker.New(docker.Config{Address: h.Address})
			return 3, err
		},
		TryScript: func(ctx context.Context, a rules.App, text string) (script.Result, error) {
			return script.Run(ctx, text, []string{"DRY_RUN=1"}, "id", a.Name)
		},
		TryRegistry: func(_ context.Context, r settings.Registry) error { return errors.New("no " + r.Password.Reveal()) },
	}
	r.start()
	return r
}

func (r *rig) start() {
	s, err := New(r.t.Context(), r.parts)
	if err != nil {
		r.t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	r.t.Cleanup(srv.Close)
	r.server, r.url = s, srv.URL
	if r.client == nil {
		jar, _ := cookiejar.New(nil)
		r.client = &http.Client{Jar: jar}
	}
}

func (r *rig) ask(method, path, body string, headers ...string) (int, string) {
	r.t.Helper()
	req, _ := http.NewRequestWithContext(r.t.Context(), method, r.url+path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := r.client.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func (r *rig) want(code int, holds string, method, path, body string, headers ...string) string {
	r.t.Helper()
	got, text := r.ask(method, path, body, headers...)
	if got != code || !strings.Contains(text, holds) {
		r.t.Errorf("%s %s: %d %s, want %d with %q", method, path, got, text, code, holds)
	}
	return text
}

const good = `{"user":"ashish","password":"a long password","stay":true,"zone":"Pacific/Auckland"}`

func TestNothingWithoutSigningIn(t *testing.T) {
	r := newRig(t)
	for _, p := range []string{"/api/apps", "/api/settings", "/api/history", "/api/uptime"} {
		r.want(401, "Sign in to continue", "GET", p, "")
	}
	r.want(401, "Sign in to continue", "POST", "/api/act", `{}`)
	r.want(200, `"first":true`, "GET", "/api/hello", "")
	r.want(400, "at least 8", "POST", "/api/sign-in", `{"user":"ashish","password":"short"}`)
	r.want(200, "ok", "POST", "/api/sign-in", good) // the first one makes the account
	r.want(200, "plex", "GET", "/api/apps", "")
	if zone := r.keep.Get().Server.ScheduleZone; zone != "Pacific/Auckland" {
		t.Errorf("schedules are in %s", zone)
	}
	r.client.Jar, _ = cookiejar.New(nil) // another browser
	r.want(401, "", "GET", "/api/apps", "")
	r.want(401, "Incorrect username or password", "POST", "/api/sign-in", `{"user":"ashish","password":"wrong"}`)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.want(403, "current password", "POST", "/api/password", `{"now":"no","next":"another password"}`)
	r.want(200, "ok", "POST", "/api/password", `{"now":"a long password","next":"another password"}`)
	r.want(200, "", "GET", "/api/apps", "")
	r.want(200, "ok", "POST", "/api/sign-out", "")
	r.want(401, "", "GET", "/api/apps", "")
	const stranger = "203.0.113.9"
	for range fewGuesses {
		r.ask("POST", "/api/sign-in", `{"user":"ashish","password":"wrong"}`, "X-Forwarded-For", "10.0.0.1, "+stranger)
	}
	r.want(429, "in a minute", "POST", "/api/sign-in", `{"user":"ashish","password":"another password"}`, "X-Forwarded-For", stranger)
	r.want(200, "ok", "POST", "/api/sign-in", `{"user":"ashish","password":"another password"}`) // no stranger keeps the owner out
}

func TestASessionSurvivesARestart(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	s, err := New(t.Context(), r.parts)
	if err != nil || len(s.who.In) != 1 {
		t.Errorf("%v %v", s.who.In, err)
	}
}

func TestAnotherSiteCantChangeAnything(t *testing.T) {
	r := newRig(t)
	r.want(403, "other sites", "POST", "/api/sign-in", good, "Origin", "https://evil.example")
	r.want(200, "ok", "POST", "/api/sign-in", good, "Origin", r.url)
}

func TestSecretsStayHereAndSurviveASave(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	text := r.want(200, secret.Mask, "GET", "/api/settings", "")
	for _, leak := range []string{"hush", "$2a$"} {
		if strings.Contains(text, leak) {
			t.Errorf("%q must never leave", leak)
		}
	}
	if _, apps := r.ask("GET", "/api/apps", ""); strings.Contains(apps, "TOKEN") {
		t.Error("an app's environment holds secrets, and stays here")
	}
	var got struct {
		Settings map[string]any
		Version  int
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	got.Settings["server"].(map[string]any)["name"] = "Tower"
	body, _ := json.Marshal(got)
	r.want(200, `"name":"Tower"`, "PUT", "/api/settings", string(body))
	s := r.keep.Get()
	if s.Logins[0].Password != "hush" || s.Checks[1].Target.Beat != "beat-token" || s.SignIn.People[0].Hash == "" {
		t.Errorf("lost a secret: %#v %#v", s.Logins, s.SignIn)
	}
	r.want(409, "", "PUT", "/api/settings", string(body)) // from before the last save
	got.Version = r.keep.Version()
	got.Settings["look"].(map[string]any)["graph"] = "pie"
	body, _ = json.Marshal(got)
	r.want(400, "The graph type can be", "PUT", "/api/settings", string(body))
}

func TestActionsAndPauses(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.want(200, "ok", "POST", "/api/act", `{"host":"local","app":"plex","action":"restart"}`)
	r.want(200, "ok", "POST", "/api/act", `{"host":"local","app":"spare","action":"stop"}`)
	seen := map[string]bool{<-r.did: true, <-r.did: true}
	if !seen["restart plex"] || !seen["stop spare"] {
		t.Errorf("%v", seen)
	}
	r.want(404, "", "POST", "/api/act", `{"host":"local","app":"nobody","action":"stop"}`)
	r.want(400, "isn't available", "POST", "/api/act", `{"host":"local","app":"plex","action":"rm"}`)
	r.want(200, "asked for by ashish", "GET", "/api/history?app=plex&host=local", "")
	r.want(200, "ok", "POST", "/api/pause", `{"host":"local","app":"plex","on":true}`)
	r.want(200, "ok", "POST", "/api/pause", `{"check":"c2","on":true}`)
	if s := r.keep.Get(); len(s.PausedApps) != 1 || !s.Checks[1].Paused {
		t.Errorf("%v", s.PausedApps)
	}
	r.want(200, `"alone":true`, "GET", "/api/apps", "")
}

func TestTheBellPausesAnAgentAndABannerNamesTheWindow(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	err := r.keep.Change(t.Context(), func(s *settings.Settings) error {
		s.Agents = []settings.Agent{{ID: "tg", Name: "Telegram", Service: "telegram"}}
		s.Windows = []maintenance.Window{
			{ID: "w", Title: "Backup", Active: true, Everything: true, Strategy: maintenance.WhenManual, Timezone: "UTC"},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(time.Hour).Format(time.RFC3339)
	r.want(200, `"agent":"tg","paused":true`, "POST", "/api/pause", `{"agent":"tg","until":"`+until+`"}`)
	if r.keep.Get().Agents[0].PausedUntil == nil {
		t.Error("the pause is not saved")
	}
	if text := r.want(200, "", "POST", "/api/pause", `{"agent":"tg","until":null}`); strings.Contains(text, `"agent":"tg"`) ||
		r.keep.Get().Agents[0].PausedUntil != nil {
		t.Error("it is still paused:", text)
	}
	r.want(404, "no longer exists", "POST", "/api/pause", `{"agent":"gone"}`)
	r.want(200, `"windows":[{"id":"w","name":"Backup","all":true`, "GET", "/api/apps", "")
}

func TestAHeartbeatComesIn(t *testing.T) {
	r := newRig(t)
	r.want(404, "No heartbeat", "GET", "/beat/guess", "")
	r.want(200, "ok", "POST", "/beat/beat-token", "", "Origin", "https://elsewhere.example")
	for range 100 {
		_, _ = r.out.Look(t.Context())
		if a := r.out.Answers()["Backup"]; a.Healthy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("%+v", r.out.Answers())
}

func TestEveryAddressOpensThePage(t *testing.T) {
	r := newRig(t)
	for _, p := range []string{"/", "/settings/checks/c1", "/apps/local/my.app"} {
		r.want(200, "<title>page", "GET", p, "")
	}
	r.want(200, "js", "GET", "/app.js", "")
	r.want(404, "", "GET", "/missing.js", "")
	r.want(404, "", "GET", "/api/nothing", "")
}

func TestTryingThingsOut(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.want(200, `"value":"1"`, "POST", "/api/try/check", `{"match":{"names":["ple"]}}`)
	r.want(200, "No matching containers", "POST", "/api/try/check", `{"match":{"names":["nobody"]}}`)
	r.want(200, `"ok":false`, "POST", "/api/try/check", `{"kind":"tcp","timeout":"1s","target":{"address":"127.0.0.1:1"}}`)
	r.want(
		200,
		"would fix plex",
		"POST",
		"/api/try/script",
		`{"host":"local","app":"plex","script":"[ $DRY_RUN = 1 ] && echo would fix $2"}`,
	)
	r.want(200, "code 3", "POST", "/api/try/script", `{"script":"exit 3"}`)
	r.want(200, `"value":"3"`, "POST", "/api/try/host", `{"address":"/var/run/docker.sock"}`)
	r.want(200, "no typed", "POST", "/api/try/registry", `{"password":"typed"}`)
	r.want(200, "missing", "POST", "/api/try/agent", `{"service":"telegram"}`)
}

func TestTheBell(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	note := func(app string, k rules.Kind, ago time.Duration) {
		e := store.Entry{At: time.Now().Add(-ago), App: rules.App{Host: "local", Name: app}, Event: rules.Event{Kind: k, Why: "it broke"}}
		if err := r.file.Note(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}
	note("old", rules.GaveUp, 3*time.Hour)
	note("old", rules.Recovered, 2*time.Hour)
	note("sonarr", rules.GaveUp, time.Hour)
	var list []alert
	if err := json.Unmarshal([]byte(r.want(200, "sonarr needs attention", "GET", "/api/alerts", "")), &list); err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	r.want(200, `"read":true`, "POST", "/api/alerts", `{"read":["`+list[0].ID+`"]}`)
	r.want(200, "[]", "POST", "/api/alerts", `{"gone":["`+list[0].ID+`"]}`)
	r.server.parts.Newer = func() *Release { return &Release{Version: "1.1"} }
	err := r.keep.Change(t.Context(), func(s *settings.Settings) error {
		s.Windows = []maintenance.Window{
			{ID: "w1", Title: "Backup", Active: true, Everything: true, Strategy: maintenance.WhenManual, Timezone: "UTC"},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r.want(200, "Backup is active", "GET", "/api/alerts", "")
	r.want(200, "Chowkidar 1.1 is available", "GET", "/api/alerts", "")
	r.server.parts.Begins = time.Now().Add(-time.Hour)
	if err := json.Unmarshal([]byte(r.want(200, "Monitoring active", "GET", "/api/alerts", "")), &list); err != nil ||
		list[len(list)-1].Kind != "running" {
		t.Errorf("%v %v", list, err)
	}
	note("sonarr", rules.GaveUp, 0)
	r.want(200, "sonarr needs attention", "GET", "/api/alerts", "") // again is a new alert
}

func TestABackupHoldsEverythingButNoPlainSecret(t *testing.T) {
	r := newRig(t)
	r.want(401, "", "GET", "/api/backup", "")
	r.want(200, "ok", "POST", "/api/sign-in", good)
	text := r.want(200, "SQLite format 3", "GET", "/api/backup", "")
	if strings.Contains(text, "hush") || !strings.Contains(text, "enc:v1:") {
		t.Error("the settings must stay sealed")
	}
}

func TestTheBellFollowsAMaintenanceWindow(t *testing.T) {
	day := func(hour int) time.Time { return time.Date(2026, 6, 2, hour, 30, 0, 0, time.UTC) }
	set := settings.Settings{
		Windows: []maintenance.Window{
			{
				ID:         "w",
				Title:      "Backup",
				Active:     true,
				Everything: true,
				Strategy:   maintenance.WhenCron,
				Timezone:   "UTC",
				Cron:       &maintenance.Cron{Expression: "0 7 * * *", DurationMinutes: 90},
				CreatedAt:  day(0),
			},
		},
	}
	for hour, want := range map[int]string{7: "began", 9: "upcoming began ended"} {
		var kinds []string
		for _, a := range maintained(set, day(hour)) {
			kinds = append(kinds, a.Kind)
		}
		if got := strings.Join(kinds, " "); !strings.HasSuffix(got, want) {
			t.Errorf("at %d:30 it says %q, not %q", hour, got, want)
		}
	}
	set.Windows[0].Active = false
	if got := maintained(set, day(9)); len(got) != 0 {
		t.Errorf("a window that is off says %v", got)
	}
}
