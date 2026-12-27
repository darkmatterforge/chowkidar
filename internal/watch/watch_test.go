package watch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/store"
)

type host struct {
	name string
	mu   sync.Mutex
	apps map[string]rules.Result
	down error
	did  []string
	hold chan struct{} // when set, actions wait for it
}

func (h *host) ID() string { return h.name }

func (h *host) Look(context.Context) (map[string]Seen, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]Seen{}
	for n, r := range h.apps {
		out[n] = Seen{Reading: rules.Reading{Result: r, Why: string(r)}}
	}
	return out, h.down
}

func (h *host) Pace() (time.Duration, time.Duration) { return time.Second, time.Second }

// doer does what it is told on the stand-in hosts.
type doer []*host

func (d doer) Do(_ context.Context, a rules.App, _ rules.Facts, _ Check, action string) (string, error) {
	for _, h := range d {
		if h.name == a.Host {
			return "it ran", h.act(a.Name, action)
		}
	}
	return "", errors.New("no such host")
}

func (d doer) Judge(_ context.Context, a rules.App, _ rules.Facts, c Check) rules.Reading {
	return rules.Reading{Result: rules.Result(c.HealthScript), Why: "the script said so about " + a.Name}
}

func (h *host) act(app, action string) error {
	if h.hold != nil {
		<-h.hold
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.did = append(h.did, action+" "+app)
	return nil
}

type rig struct {
	*Watcher
	t     *testing.T
	now   time.Time
	setup Setup
	log   bytes.Buffer
	file  *store.Store
	hosts []*host
}

func newRig(t *testing.T, path string, hosts ...*host) *rig {
	t.Helper()
	file, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	r := &rig{t: t, now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), file: file, hosts: hosts}
	r.setup.Checks = []Check{
		{
			Check:   rules.Check{ID: "all", Name: "Everything", Match: func(rules.App, rules.Facts) rules.Fit { return rules.Covers }},
			Policy:  rules.Defaults(),
			Every:   time.Minute,
			Timeout: time.Second,
		},
	}
	r.setup.HostNames = map[string]string{"edge": "Edge box"}
	list := make([]Host, len(hosts))
	for i, h := range hosts {
		list[i] = h
	}
	r.Watcher = New(
		file,
		doer(hosts),
		func() Setup { return r.setup },
		slog.New(slog.NewTextHandler(&r.log, nil)),
		func(store.Entry, string) {},
		2,
		list...)
	r.Now = func() time.Time { return r.now }
	if err := r.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) minutes(n int) {
	for range n {
		for _, h := range r.hosts {
			r.Pass(r.t.Context(), h, time.Second)
		}
		r.running.Wait()
		r.now = r.now.Add(time.Minute)
	}
}

func TestFixesGoToTheRightHost(t *testing.T) {
	tower := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Good}}
	edge := &host{name: "edge", apps: map[string]rules.Result{"web": rules.Bad}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), tower, edge)
	r.minutes(20)
	if len(tower.did) != 0 || len(edge.did) != 3 {
		t.Errorf("tower did %v, edge did %v", tower.did, edge.did)
	}
	for _, want := range []string{`msg=FAILING`, `msg=FIX app=web host="Edge box" check=Everything why=bad action=restart try=1 of=3`, `msg=WAITING`, `next=00:03:00`, `msg=GAVE-UP`} {
		if !strings.Contains(r.log.String(), want) {
			t.Errorf("log has no %q:\n%s", want, r.log.String())
		}
	}
}

func TestAnOfflineHostIsNotJudged(t *testing.T) {
	h := &host{name: "edge", apps: map[string]rules.Result{"web": rules.Bad}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	r.minutes(3)
	h.down = errors.New("no route")
	r.minutes(60)
	if spans, _ := r.file.Spans(t.Context(), time.Time{}); len(spans) != 5 || spans[3].Mood != rules.Down ||
		spans[4].Mood != rules.Unmeasured {
		t.Errorf("time out of sight must not be measured: %+v", spans)
	} else if spans[0].App.Name != "" || spans[0].Mood != rules.Up || spans[1].Mood != rules.Down {
		t.Errorf("the host itself was up, then down: %+v", spans[:2])
	}
	if _, hosts := r.Snapshot(); !hosts["edge"].Lost || hosts["edge"].Why != "no route" {
		t.Errorf("%+v", hosts)
	}
	got, _ := r.file.Records(t.Context())
	if a := (rules.App{Host: "edge", Name: "web"}); got[a].State != rules.Unknown || got[a].Tries != 1 || len(h.did) != 1 {
		t.Errorf("%+v did=%v", got[a], h.did)
	}
}

func TestTriesAndPausesSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	h := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Bad}}
	first := newRig(t, path, h)
	first.minutes(4) // two tries
	second := newRig(t, path, h)
	second.now = first.now
	second.minutes(30)
	if len(h.did) != 3 {
		t.Errorf("%d restarts in all, want 3: a restart of Chowkidar must not reset the count", len(h.did))
	}
}

func TestPauseTakesEffectAtOnce(t *testing.T) {
	h := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Bad}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	r.minutes(2)
	r.setup.PausedApps = []rules.App{{Host: "tower", Name: "web"}}
	r.minutes(30)
	if len(h.did) != 0 {
		t.Errorf("a paused app was touched: %v", h.did)
	}
}

func TestButtonsNeverRunBesideAFix(t *testing.T) {
	h := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Bad}, hold: make(chan struct{})}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	web := rules.App{Host: "tower", Name: "web"}
	for range 3 {
		r.Pass(t.Context(), h, time.Second)
		r.now = r.now.Add(time.Minute)
	}
	if err := r.Press(t.Context(), web, "stop", "admin"); !errors.Is(err, rules.ErrBusy) {
		t.Errorf("press beside a fix: %v", err)
	}
	close(h.hold)
	r.running.Wait()
	if err := r.Press(t.Context(), web, "stop", "admin"); err != nil {
		t.Error(err)
	}
	r.running.Wait()
	if got := strings.Join(h.did, ","); got != "restart web,stop web" {
		t.Error(got)
	}
	if err := r.Press(t.Context(), rules.App{Host: "tower", Name: "nope"}, "stop", "admin"); !errors.Is(err, ErrNoApp) {
		t.Error(err)
	}
}

// scale is a host that can say how much memory its apps use.
type scale struct {
	*host
	percent float64
	err     error
}

func (s scale) Memory(context.Context, rules.Facts) (float64, error) { return s.percent, s.err }

func TestTooMuchMemoryIsBad(t *testing.T) {
	h := &host{name: "tower"}
	in := Seen{Reading: rules.Reading{Result: rules.Good}}
	for _, c := range []struct {
		on   Host
		want rules.Result
	}{{h, rules.Good}, {scale{h, 89, nil}, rules.Good}, {scale{h, 95, nil}, rules.Bad}, {scale{h, 95, errors.New("gone")}, rules.Good}} {
		if got := weigh(t.Context(), c.on, in, 90); got.Result != c.want {
			t.Errorf("%+v: %+v", c.on, got)
		}
	}
}

func TestAHealthScriptJudgesRunningApps(t *testing.T) {
	h := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Good, "off": rules.StoppedClean}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	r.setup.Checks[0].HealthScript = string(rules.Bad)
	r.minutes(3)
	if got := strings.Join(h.did, ","); got != "restart web" || !strings.Contains(r.log.String(), "the script said so about web") {
		t.Errorf("%q\n%s", got, r.log.String())
	}
}

// slow is a host whose answers come at its own pace.
type slow struct{ age Age }

func (*slow) ID() string                           { return "outside" }
func (*slow) Pace() (time.Duration, time.Duration) { return time.Second, time.Second }
func (s *slow) Look(context.Context) (map[string]Seen, error) {
	return map[string]Seen{"site": {Reading: rules.Reading{Result: rules.Bad, Why: "down"}, Age: s.age}}, nil
}

func TestAnAnswerIsJudgedOnce(t *testing.T) {
	r, s := newRig(t, filepath.Join(t.TempDir(), "c.db")), &slow{Fresh}
	site := rules.App{Host: "outside", Name: "site"}
	for i, age := range []Age{Fresh, Judged, Judged, Fresh} {
		s.age = age
		r.Pass(t.Context(), s, time.Second)
		if want := []int{1, 1, 1, 2}[i]; r.apps[site].record.Bad != want {
			t.Errorf("look %d: %d bad checks, want %d", i, r.apps[site].record.Bad, want)
		}
	}
}

func TestAppsWithoutACheckAreMeasuredQuietly(t *testing.T) {
	h := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Good, "off": rules.StoppedClean}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	r.setup.Checks = nil
	moods := func() (list []rules.Mood) {
		spans, _ := r.file.Spans(t.Context(), time.Time{})
		for _, sp := range spans {
			if sp.App.Name == "web" {
				list = append(list, sp.Mood)
			}
			if sp.App.Name == "off" && sp.Mood != rules.Unmeasured {
				t.Error("a stopped app was measured")
			}
		}
		return list
	}
	r.minutes(3)
	h.apps["web"] = rules.Bad
	r.minutes(2)
	h.apps["web"] = rules.Good // it was only starting again
	r.minutes(3)
	if got := moods(); len(got) != 1 || got[0] != rules.Up {
		t.Errorf("a restart counted: %v", got)
	}
	h.apps["web"] = rules.Bad
	r.minutes(5)
	if got := moods(); len(got) != 2 || got[1] != rules.Down {
		t.Errorf("%v", got)
	}
	if len(h.did) != 0 || strings.Contains(r.log.String(), "FAILING") {
		t.Errorf("something was done about it: %v\n%s", h.did, r.log.String())
	}
}

func TestRemovedAppsAreForgotten(t *testing.T) {
	h := &host{name: "tower", apps: map[string]rules.Result{"web": rules.Good}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	r.minutes(1)
	h.apps = nil
	r.minutes(20)
	if got, _ := r.file.Records(t.Context()); len(got) != 1 {
		t.Error("forgotten while an update could still be running")
	}
	r.minutes(20)
	if got, _ := r.file.Records(t.Context()); len(got) != 0 {
		t.Errorf("still remembered: %v", got)
	}
}

func TestHandsOffHostsAreOnlyTalkedAbout(t *testing.T) {
	h := &host{name: "edge", apps: map[string]rules.Result{"web": rules.Bad}}
	r := newRig(t, filepath.Join(t.TempDir(), "c.db"), h)
	r.setup.HandsOff = map[string]bool{"edge": true}
	r.minutes(20)
	got, _ := r.file.Records(t.Context())
	if a := (rules.App{Host: "edge", Name: "web"}); len(h.did) != 0 || got[a].State != rules.NeedsYou {
		t.Errorf("%+v did=%v", got[a], h.did)
	}
	if c, _ := (Setup{Checks: r.setup.Checks}).owner(rules.App{Name: "web"}, rules.Facts{Cannot: []string{"restart"}}); c.Policy.Action != "" {
		t.Error("a check can't do what the host doesn't allow")
	}
}
