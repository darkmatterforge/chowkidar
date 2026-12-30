package update

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/registry"
	"chowkidar/internal/rules"
	"chowkidar/internal/secret"
	"chowkidar/internal/send"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/watch"
)

// host is a stand-in Docker host whose apps run images by name.
type host struct {
	runs    map[string]string // app to image
	aside   map[string]string
	sick    string // an image that never gets healthy
	pullErr error
	did     []string
}

func (h *host) ID() string { return "tower" }
func (h *host) Look(context.Context) (map[string]watch.Seen, error) {
	out := map[string]watch.Seen{}
	for a := range h.runs {
		out[a] = watch.Seen{}
	}
	return out, nil
}
func (h *host) One(_ context.Context, app string) (rules.Reading, error) {
	if h.runs[app] == h.sick {
		return rules.Reading{Result: rules.Bad, Why: "unhealthy"}, nil
	}
	return rules.Reading{Result: rules.Good}, nil
}
func (h *host) Image(_ context.Context, app string) (watch.Running, error) {
	return watch.Running{Name: h.runs[app], ID: "id of " + h.runs[app], Digests: []string{"digest of " + h.runs[app]}}, nil
}
func (h *host) Pull(_ context.Context, image, user, _ string) error {
	h.did = append(h.did, strings.TrimSpace("pull "+image+" "+user))
	return h.pullErr
}
func (h *host) Replace(_ context.Context, app, image string, copyData bool) error {
	what := "replace "
	if copyData {
		what = "copy and replace "
	}
	h.did = append(h.did, what+app)
	h.aside[app], h.runs[app] = h.runs[app], image
	return nil
}
func (h *host) Keep(_ context.Context, app string) error {
	h.did = append(h.did, "keep "+app)
	return nil
}
func (h *host) Undo(_ context.Context, app string) error {
	h.did = append(h.did, "undo "+app)
	if old := h.aside[app]; old != "" {
		h.runs[app] = old
	}
	return nil
}
func (h *host) Tag(_ context.Context, id, image string) error {
	h.did = append(h.did, "tag "+id+" as "+image)
	return nil
}
func (h *host) Clean(_ context.Context, _ time.Time, images []string) error {
	h.did = append(h.did, "clean "+strings.Join(images, ","))
	return nil
}

type rig struct {
	*Updater
	t    *testing.T
	h    *host
	s    settings.Settings
	file *store.Store
	said []string
	now  time.Time
	log  bytes.Buffer
}

func newRig(t *testing.T, runs map[string]string) *rig {
	t.Helper()
	file, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	r := &rig{
		t:    t,
		h:    &host{runs: runs, aside: map[string]string{}},
		s:    settings.Defaults(),
		file: file,
		now:  time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC),
	}
	r.s.Updates.MinAge = 0
	r.start()
	return r
}

func (r *rig) start() {
	u, err := New(
		r.t.Context(),
		r.file,
		func() settings.Settings { return r.s },
		func(m send.Message) { r.said = append(r.said, m.Title) },
		nil,
		slog.New(slog.NewTextHandler(&r.log, nil)),
		r.h,
	)
	if err != nil {
		r.t.Fatal(err)
	}
	u.pace = time.Millisecond
	// web 1.0 has a 1.1 and a 2.0; everything else has a .1 of itself; secret needs a login
	u.find = func(_ context.Context, image string, _ bool, l registry.Login) (registry.Newest, error) {
		base, tag, _ := strings.Cut(image, ":")
		switch {
		case strings.HasPrefix(base, "private.example") && l.User == "":
			return registry.Newest{}, registry.ErrNoLogin
		case tag == "1.0":
			return registry.Newest{Tag: "1.1", Digest: "digest of " + base + ":1.1", Bigger: "2.0"}, nil
		}
		return registry.Newest{Tag: tag, Digest: "digest of " + image}, nil
	}
	r.Updater = u
}

func (r *rig) at(clock string, days int) {
	c, _ := time.Parse("15:04", clock)
	r.now = time.Date(2027, 3, 1+days, c.Hour(), c.Minute(), 0, 0, time.UTC)
	r.turn(r.t.Context(), r.now)
}

func (r *rig) did(want string) {
	r.t.Helper()
	if got := strings.Join(r.h.did, "; "); got != want {
		r.t.Errorf("did %q, want %q", got, want)
	}
	r.h.did = nil
}

func TestInstallsAtNightAndLeavesTheRestAlone(t *testing.T) {
	r := newRig(t, map[string]string{"web": "web:1.0", "db": "postgres:1.0", "quiet": "quiet:1.0", "same": "same:latest"})
	r.s.Updates.Apps = map[string]string{"tower/quiet": "tell"}
	r.at("12:00", 0)
	r.did("") // found, but it isn't time
	apps, _, _ := r.Apps()
	if a := apps["tower/web"]; a.New != "web:1.1" || a.Bigger != "web:2.0" || apps["tower/same"].New != "" {
		t.Errorf("%+v", apps)
	}
	r.at("03:01", 1)
	r.did("pull web:1.1; replace web; keep web")
	r.at("03:02", 1)
	r.did("") // once a night
	made, _ := r.file.History(t.Context(), store.Page{Limit: 9})
	if len(made) != 1 || made[0].Kind != rules.Updated || made[0].Why != "web:1.0 to web:1.1" {
		t.Errorf("%+v", made)
	}

	r.s.Updates.Databases = true
	r.h.runs["web"] = "web:1.0"
	r.at("03:01", 2)
	r.did("pull web:1.1; replace web; keep web; pull postgres:1.1; copy and replace db; keep db") // the database last
}

func TestASickVersionGoesBackAndIsNotTriedAgain(t *testing.T) {
	r := newRig(t, map[string]string{"web": "web:1.0"})
	r.h.sick = "web:1.1"
	r.at("12:00", 0)
	r.at("03:01", 1)
	r.did("pull web:1.1; replace web; undo web")
	if r.h.runs["web"] != "web:1.0" || len(r.said) != 1 || r.said[0] != "web update rolled back" {
		t.Errorf("%v %v", r.h.runs, r.said)
	}
	r.at("03:01", 2)
	r.did("")
	if err := r.Install(rules.App{Host: "tower", Name: "web"}, "web:2.0", "ashish"); err != nil {
		t.Fatal(err)
	}
	r.at("12:00", 2)
	r.did("pull web:2.0; replace web; keep web") // someone said so, at any hour
	r.Tidy(t.Context(), time.Now().Add(8*24*time.Hour))
	r.did("clean id of web:1.0")
}

func TestAskingTwiceInstallsOnce(t *testing.T) {
	r, web := newRig(t, map[string]string{"web": "web:1.0"}), rules.App{Host: "tower", Name: "web"}
	r.at("12:00", 0)
	for range 2 {
		if err := r.Install(web, "web:1.1", "ashish"); err != nil {
			t.Fatal(err)
		}
	}
	r.at("12:01", 0)
	r.did("pull web:1.1; replace web; keep web")
	if err := r.Install(web, "web:1.1", "ashish"); err != nil { // an old page, still showing the button
		t.Fatal(err)
	}
	r.at("12:02", 0)
	r.did("")
}

func TestAFailedDownloadIsTriedAgain(t *testing.T) {
	r := newRig(t, map[string]string{"web": "web:1.0"})
	r.h.pullErr = errors.New("no space")
	r.at("12:00", 0)
	r.at("03:01", 1)
	r.did("pull web:1.1")
	r.h.pullErr = nil
	r.at("03:01", 2)
	r.did("pull web:1.1; replace web; keep web")
}

func TestARestartInTheMiddlePutsTheOldOneBack(t *testing.T) {
	r := newRig(t, map[string]string{"web": "web:1.0"})
	r.at("12:00", 0)
	r.setDoing(t.Context(), &Doing{App: rules.App{Host: "tower", Name: "web"}, From: "web:1.0", To: "web:1.1"})
	if len(r.Busy()) != 1 {
		t.Error("the watcher must leave it alone meanwhile")
	}
	r.start()
	r.putRight(t.Context())
	r.did("undo web")
	if len(r.Busy()) != 0 {
		t.Error("and look after it again")
	}
}

func TestAPrivateRegistryNeedsALogin(t *testing.T) {
	r := newRig(t, map[string]string{"app": "private.example/app:1.0"})
	r.at("12:00", 0)
	if apps, _, _ := r.Apps(); apps["tower/app"].NoLogin != "private.example" {
		t.Errorf("%+v", apps)
	}
	r.s.Registries = []settings.Registry{{Address: "https://private.example/", User: "robot", Password: secret.Text("pw")}}
	r.LookNow()
	r.at("12:01", 0)
	if apps, _, _ := r.Apps(); apps["tower/app"].NoLogin != "" || apps["tower/app"].New == "" {
		t.Errorf("%+v", apps)
	}
	r.at("03:01", 1)
	r.did("pull private.example/app:1.1 robot; replace app; keep app")
}

func TestNewVersionsWaitUntilTheyAreOldEnough(t *testing.T) {
	r := newRig(t, map[string]string{"web": "web:1.0"})
	r.s.Updates.MinAge = settings.Span(3 * 24 * time.Hour)
	r.at("12:00", 0)
	for day := 1; day <= 3; day++ {
		r.at("03:01", day)
	}
	r.did("")
	r.at("03:01", 4)
	r.did("pull web:1.1; replace web; keep web")
}

func TestGoingBackAndSkipping(t *testing.T) {
	web := rules.App{Host: "tower", Name: "web"}
	r := newRig(t, map[string]string{"web": "web:1.0"})
	r.at("12:00", 0)
	r.at("03:01", 1)
	r.did("pull web:1.1; replace web; keep web")
	if err := r.Back(t.Context(), web, 0); err != nil {
		t.Fatal(err)
	}
	r.at("12:00", 1)
	r.did("pull web:1.0; replace web; keep web")
	r.LookNow()
	r.at("13:00", 1)
	r.at("03:01", 2)
	r.did("") // it doesn't come straight back
	if apps, _, _ := r.Apps(); apps["tower/web"].New != "" || apps["tower/web"].Bigger != "web:2.0" {
		t.Errorf("%+v", apps["tower/web"])
	}
	if err := r.Skip(t.Context(), web); err != nil {
		t.Fatal(err)
	}
	r.LookNow()
	r.at("12:00", 2)
	if apps, _, _ := r.Apps(); apps["tower/web"].Bigger != "" {
		t.Error("a skipped version must stay away")
	}
	if r.Back(t.Context(), web, 9) == nil {
		t.Error("there aren't that many")
	}

	same := newRig(t, map[string]string{"web": "web:latest"})
	same.at("12:00", 0)
	same.state.Apps["tower/web"].Past = []Change{{From: "web:latest", To: "web:latest", OldID: "sha256:old"}}
	if err := same.Back(t.Context(), web, 0); err != nil {
		t.Fatal(err)
	}
	same.at("12:01", 0)
	same.did("tag sha256:old as web:latest; replace web; keep web")
}

func TestRound(t *testing.T) {
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC) // a Wednesday
	for want, u := range map[string]settings.Updates{
		"2027-03-10 03:00": {Install: "day", At: "03:00"},
		"2027-03-09 22:00": {Install: "day", At: "22:00"},
		"2027-03-07 22:00": {Install: "week", Day: 0, At: "22:00"},
		"2027-03-01 04:00": {Install: "month", Day: 1, At: "04:00"},
		"2027-03-10 11:30": {Install: "cron", Cron: "30 * * * *"},
	} {
		if got := round(u, time.UTC, now).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%+v: %s, want %s", u, got, want)
		}
	}
	kiwi, _ := time.LoadLocation("Pacific/Auckland")
	if got := round(settings.Updates{Install: "day", At: "03:00"}, kiwi, now); got.UTC().Hour() != 14 {
		t.Errorf("the time is the person's own: %v", got)
	}
}

func TestIsDatabase(t *testing.T) {
	for image, want := range map[string]bool{"postgres:16": true, "lscr.io/linuxserver/mariadb": true, "bitnami/postgresql-postgres": true, "ghcr.io/x/mongo-express": true, "nginx": false, "me/postgresty": false, "harbor.example.com:5000/redis": true} {
		if got := IsDatabase(image); got != want {
			t.Errorf("%s: %v", image, got)
		}
	}
}

func TestAnotherToolsAppsWaitForAPerson(t *testing.T) {
	now := time.Now()
	u := settings.Updates{Do: "install"}
	a := App{Image: "web:1", New: "web:2", Digest: "d", Keeper: "Argo CD"}
	if to := a.next("k/web", u, true, now); to != "" {
		t.Error("Argo CD would undo it", to)
	}
	u.Apps = map[string]string{"k/web": "install"}
	if to := a.next("k/web", u, true, now); to != "web:2" {
		t.Error("someone asked for it", to)
	}
	a.Approved, a.Fixed = "web:2", true
	if to := a.next("k/web", u, true, now); to != "" {
		t.Error("it can't be done", to)
	}
}

func TestTheLogNamesTheHostAsThePageDoes(t *testing.T) {
	r := newRig(t, map[string]string{"web": "web:1.0"})
	r.s.Hosts = []settings.Host{settings.NewHost("tower", "Edge box", "")}
	r.at("12:00", 0)
	if err := r.Install(rules.App{Host: "tower", Name: "web"}, "web:1.1", "ann"); err != nil {
		t.Fatal(err)
	}
	r.at("12:01", 0)
	if log := r.log.String(); strings.Contains(log, "host=tower") || strings.Count(log, `host="Edge box"`) != 3 {
		t.Error(log)
	}
}
