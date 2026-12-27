// Package watch looks at every host on its own, applies the rules to what it
// sees, saves each decision and runs the fixes. A slow or offline host never holds
// up another, and an action always goes to the host the app is on.
package watch

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/store"
)

// Seen is one app as a host shows it.
type Seen struct {
	rules.Reading
	rules.Facts
	Age Age
}

// Age says whether a reading may be judged now.
type Age int

const (
	Current Age = iota // whenever its check is due
	Fresh              // new since the last look, so judge it now
	Judged             // the same as last time
)

// Host is one machine with apps on it.
type Host interface {
	ID() string
	Look(ctx context.Context) (map[string]Seen, error) // by app name
	Pace() (every, timeout time.Duration)              // how often to look, and how long to wait
}

// Weigher is a host that knows how much memory an app uses, as a percentage of its limit.
type Weigher interface {
	Memory(ctx context.Context, f rules.Facts) (percent float64, err error)
}

// Check is a check with everything the watcher needs to follow it.
type Check struct {
	rules.Check
	rules.Policy
	Every   time.Duration
	Timeout time.Duration // for one action, or one run of the health script

	HealthScript string // judges a running app in place of Docker
	MemoryBelow  int    // percent of its limit; 0: any
	Script       string // for the action "script"
	FixApp       rules.App
}

// Doer carries out one action. The watcher decides, it does.
type Doer interface {
	// Do returns what a script printed, also when it failed.
	Do(ctx context.Context, a rules.App, f rules.Facts, c Check, action string) (said string, err error)
	// Judge runs a check's health script on an app.
	Judge(ctx context.Context, a rules.App, f rules.Facts, c Check) rules.Reading
}

// Setup is what the settings ask for at this moment.
type Setup struct {
	Checks     []Check
	PausedApps []rules.App
	Windows    []rules.Window
	HostNames  map[string]string    // by host ID, for the logs
	HandsOff   map[string]bool      // hosts whose apps no check may fix
	Busy       map[rules.App]string // apps something else is working on, and what
}

// Listener hears every decision, and which check made it. It must not block. A decision
// about no app is about the host itself.
type Listener func(e store.Entry, checkID string)

// Memory is where records and decisions are kept.
type Memory interface {
	Records(ctx context.Context) (map[rules.App]rules.Record, error)
	Save(ctx context.Context, a rules.App, r rules.Record, made []store.Entry) error
	Forget(ctx context.Context, a rules.App) error
	Note(ctx context.Context, e store.Entry) error
	Mark(ctx context.Context, host string, now time.Time, moods map[string]rules.Mood, gap time.Duration) error
}

// How often uptime is written when nothing changes, and the longest silence that
// still counts as measured.
const (
	markEvery = 30 * time.Second
	markGap   = 3 * time.Minute
)

// Watcher follows the apps of all its hosts.
type Watcher struct {
	Memory Memory
	Doer   Doer
	Setup  func() Setup
	Log    *slog.Logger
	Tell   Listener
	Now    func() time.Time

	hosts   map[string]Host
	slots   chan struct{} // how many fixes may run side by side
	running sync.WaitGroup

	mu        sync.Mutex
	apps      map[rules.App]*app
	marked    map[string]marks           // by host
	reached   map[string]Reach           // how each host answered last time
	unchecked map[string]map[string]Seen // apps no check covers, by host
	badLooks  map[string]map[string]int  // how often in a row each of those looked bad
	wake      map[string]chan struct{}   // by host, to look before its next turn
}

// Reach is how a host answered the last time it was looked at.
type Reach struct {
	Lost  bool
	Why   string
	Since time.Time
	Held  string // the maintenance window that covers it, or empty
}

func (r Reach) mood() rules.Mood {
	switch {
	case r.Held != "":
		return rules.Unmeasured
	case r.Lost:
		return rules.Down
	}
	return rules.Up
}

type marks struct {
	at    time.Time
	moods map[string]rules.Mood
}

type app struct {
	record rules.Record
	facts  rules.Facts
	last   rules.Reading
	check  string
	held   string
	next   time.Time // when its check is due
	seen   time.Time
	forget time.Duration // how long to remember it once it is gone
}

// New returns a watcher that runs at most `fixes` actions at a time.
func New(m Memory, do Doer, setup func() Setup, log *slog.Logger, tell Listener, fixes int, hosts ...Host) *Watcher {
	w := &Watcher{
		Memory:    m,
		Doer:      do,
		Setup:     setup,
		Log:       log,
		Tell:      tell,
		Now:       time.Now,
		hosts:     map[string]Host{},
		slots:     make(chan struct{}, max(fixes, 1)),
		apps:      map[rules.App]*app{},
		marked:    map[string]marks{},
		reached:   map[string]Reach{},
		unchecked: map[string]map[string]Seen{},
		badLooks:  map[string]map[string]int{},
		wake:      map[string]chan struct{}{},
	}
	for _, h := range hosts {
		w.hosts[h.ID()], w.wake[h.ID()] = h, make(chan struct{}, 1)
	}
	return w
}

// Load reads back what was remembered. Call it once, before Run.
func (w *Watcher) Load(ctx context.Context) error {
	records, err := w.Memory.Records(ctx)
	if err != nil {
		return err
	}
	setup, now := w.Setup(), w.Now()
	for a, r := range records {
		c, _ := setup.owner(a, rules.Facts{})
		w.apps[a] = &app{record: rules.Wake(r, c.Policy, now), seen: now}
	}
	return nil
}

// Run watches until ctx ends, then waits for running actions to finish.
func (w *Watcher) Run(ctx context.Context) {
	var hosts sync.WaitGroup
	for _, h := range w.hosts {
		hosts.Go(func() {
			every, timeout := h.Pace()
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				w.Pass(ctx, h, timeout)
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				case <-w.wake[h.ID()]:
				}
			}
		})
	}
	hosts.Wait()
	w.running.Wait()
}

// Pass looks at one host once and steps every app whose check is due.
func (w *Watcher) Pass(ctx context.Context, h Host, timeout time.Duration) {
	setup := w.Setup()
	lookCtx, cancel := context.WithTimeout(ctx, timeout)
	seen, err := h.Look(lookCtx)
	cancel()
	if ctx.Err() != nil {
		return
	}
	w.judge(ctx, h, seen, setup)
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.Now()
	w.reach(ctx, h.ID(), err, setup, now)
	if err != nil {
		seen = map[string]Seen{}
		for a, st := range w.apps {
			if a.Host == h.ID() {
				seen[a.Name] = Seen{
					rules.Reading{Result: rules.CantTell, Why: setup.hostName(a.Host) + " can't be reached: " + err.Error()},
					st.facts,
					Current,
				}
			}
		}
	}
	unchecked, badLooks := map[string]Seen{}, map[string]int{}
	for name, in := range seen {
		a := rules.App{Host: h.ID(), Name: name}
		if c, ok := setup.owner(a, in.Facts); ok {
			w.step(ctx, a, c, in, setup, now)
		} else {
			unchecked[name] = in
			if isDown(in.Result) {
				badLooks[name] = w.badLooks[h.ID()][name] + 1
			}
		}
	}
	if err == nil {
		w.unchecked[h.ID()], w.badLooks[h.ID()] = unchecked, badLooks
	}
	w.forgetGone(ctx, h, seen, now)
	w.mark(ctx, h.ID(), setup, err == nil, now)
}

// judge asks the health scripts of the apps that are running and due, and weighs their
// memory, side by side and without holding anything else up.
func (w *Watcher) judge(ctx context.Context, h Host, seen map[string]Seen, setup Setup) {
	type found struct {
		name string
		in   rules.Reading
	}
	results := make(chan found, len(seen))
	var all sync.WaitGroup
	for name, in := range seen {
		a := rules.App{Host: h.ID(), Name: name}
		c, ok := setup.owner(a, in.Facts)
		if !ok || c.HealthScript == "" && c.MemoryBelow == 0 ||
			!(in.Result == rules.Good || in.Result == rules.Bad && in.Why == "unhealthy") ||
			!w.due(a, setup.held(a, c)) {
			continue
		}
		all.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, c.Timeout)
			defer cancel()
			if c.HealthScript != "" {
				in.Reading = w.Doer.Judge(ctx, a, in.Facts, c)
			}
			if in.Result == rules.Good && c.MemoryBelow > 0 {
				in.Reading = weigh(ctx, h, in, c.MemoryBelow)
			}
			results <- found{name, in.Reading}
		})
	}
	all.Wait()
	close(results)
	for r := range results {
		in := seen[r.name]
		in.Reading = r.in
		seen[r.name] = in
	}
}

// weigh turns a healthy reading into a bad one when the app uses too much memory. An app
// that can't be weighed keeps the reading it had.
func weigh(ctx context.Context, h Host, in Seen, below int) rules.Reading {
	s, ok := h.(Weigher)
	if !ok {
		return in.Reading
	}
	if percent, err := s.Memory(ctx, in.Facts); err == nil && percent >= float64(below) {
		return rules.Reading{Result: rules.Bad, Why: fmt.Sprintf("it uses %.0f%% of its memory, over %d%%", percent, below)}
	}
	return in.Reading
}

func (w *Watcher) due(a rules.App, held string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.apps[a]
	return held == "" && (st == nil || !w.Now().Before(st.next))
}

// reach notes when a host is lost or comes back. The first answer after a start counts
// too, because the host may have been lost before it.
func (w *Watcher) reach(ctx context.Context, host string, err error, setup Setup, now time.Time) {
	was, known := w.reached[host]
	lost, held := err != nil, rules.HeldBy(rules.App{Host: host}, rules.Check{}, nil, setup.Windows)
	if known && was.Lost == lost {
		was.Held = held
		w.reached[host] = was
		return
	}
	is := Reach{Lost: lost, Since: now, Held: held}
	if lost {
		is.Why = err.Error()
	}
	w.reached[host] = is
	e := store.Entry{At: now, App: rules.App{Host: host}, Event: rules.Event{Kind: rules.SeenAgain, Why: "it answers"}}
	if lost {
		e.Kind, e.Why = rules.LostSight, err.Error()
	}
	if known || lost {
		w.line(e, Check{})
		if err := w.Memory.Note(context.WithoutCancel(ctx), e); err != nil {
			w.Log.Error("could not save", "host", setup.hostName(host), "err", err)
		}
	}
	if held == "" {
		w.Tell(e, "")
	}
}

func (w *Watcher) step(ctx context.Context, a rules.App, c Check, in Seen, setup Setup, now time.Time) {
	held := setup.held(a, c)
	st := w.apps[a]
	if st == nil {
		st = &app{record: rules.Record{State: rules.Healthy}}
		w.apps[a] = st
	}
	st.seen, st.facts, st.forget = now, in.Facts, c.ForgetAfter
	st.last, st.check, st.held = in.Reading, c.ID, held
	pauseChanged := (held != "") != (st.record.State == rules.Paused)
	waiting := in.Age == Judged || in.Age == Current && now.Before(st.next)
	if waiting && !pauseChanged && in.Result != rules.CantTell {
		return
	}
	st.next = now.Add(c.Every)
	was := st.record
	next, made := rules.Step(was, in.Reading, held, c.Policy, now)
	if next != was || len(made) > 0 {
		w.keep(ctx, a, c, st, next, made, now)
	}
}

// keep saves a step before acting on it, so a crash can never lose a try.
func (w *Watcher) keep(ctx context.Context, a rules.App, c Check, st *app, next rules.Record, made []rules.Event, now time.Time) {
	entries := make([]store.Entry, len(made))
	for i, e := range made {
		entries[i] = store.Entry{At: now, App: a, Check: c.Name, Event: e}
	}
	if err := w.Memory.Save(context.WithoutCancel(ctx), a, next, entries); err != nil {
		w.Log.Error("could not save, so nothing was done", "app", a.Name, "host", a.Host, "err", err)
		return
	}
	st.record = next
	for _, e := range entries {
		w.line(e, c)
		w.Tell(e, c.ID)
		if e.Kind == rules.Fix {
			w.running.Go(func() { w.act(ctx, a, st.facts, c, e.Action) })
		}
	}
}

func (w *Watcher) act(ctx context.Context, a rules.App, f rules.Facts, c Check, action string) {
	w.slots <- struct{}{}
	defer func() { <-w.slots }()
	actCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.Timeout)
	defer cancel()
	go w.stopForMaintenance(actCtx, cancel, a, c)
	said, err := w.Doer.Do(actCtx, a, f, c, action)

	w.mu.Lock()
	defer w.mu.Unlock()
	now, st := w.Now(), w.apps[a]
	next, made := rules.Done(st.record, said, err, c.Policy, now)
	w.keep(ctx, a, c, st, next, made, now)
}

// stopForMaintenance ends a running action when a window opens that asks for that.
func (w *Watcher) stopForMaintenance(ctx context.Context, cancel context.CancelFunc, a rules.App, c Check) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if rules.StoppedBy(a, c.Check, w.Setup().Windows) {
				cancel()
			}
		}
	}
}

// Press runs an action someone asked for, through the same path as the fixes.
func (w *Watcher) Press(ctx context.Context, a rules.App, action, who string) error {
	setup := w.Setup()
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.apps[a]
	if st == nil {
		return w.pressUnchecked(ctx, a, action, who, setup)
	}
	c, _ := setup.owner(a, st.facts)
	now := w.Now()
	next, made, err := rules.Press(st.record, action, who, now)
	if err != nil {
		return err
	}
	w.keep(ctx, a, c, st, next, made, now)
	return nil
}

// Resume starts fixing an app again after it was given up on.
func (w *Watcher) Resume(ctx context.Context, a rules.App, who string) error {
	setup := w.Setup()
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.apps[a]
	if st == nil {
		return ErrNoApp
	}
	c, _ := setup.owner(a, st.facts)
	now := w.Now()
	next, made := rules.Resume(st.record, who, now)
	st.next = time.Time{}
	w.keep(ctx, a, c, st, next, made, now)
	return nil
}

// pressUnchecked runs an action on an app no check covers: once, noted, and with no follow-up.
func (w *Watcher) pressUnchecked(ctx context.Context, a rules.App, action, who string, setup Setup) error {
	in, ok := w.unchecked[a.Host][a.Name]
	if !ok {
		return ErrNoApp
	}
	c, _ := setup.owner(a, in.Facts)
	note := func(kind rules.Kind, why string) {
		e := store.Entry{At: w.Now(), App: a, Event: rules.Event{Kind: kind, Action: action, Why: why}}
		w.line(e, c)
		if err := w.Memory.Note(context.WithoutCancel(ctx), e); err != nil {
			w.Log.Error("could not save", "app", a.Name, "err", err)
		}
	}
	note(rules.Fix, "asked for by "+who)
	w.running.Go(func() {
		actCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.Timeout)
		defer cancel()
		why := "the action finished"
		if _, err := w.Doer.Do(actCtx, a, in.Facts, c, action); err != nil {
			why = "the action failed: " + err.Error()
		}
		note(rules.Waiting, why)
	})
	return nil
}

// forgetGone drops apps that were removed from a host that does answer. They get
// the healthy time first, because an update removes and remakes a container.
func (w *Watcher) forgetGone(ctx context.Context, h Host, seen map[string]Seen, now time.Time) {
	for a, st := range w.apps {
		if _, here := seen[a.Name]; here || a.Host != h.ID() || st.record.State == rules.Fixing {
			continue
		}
		if now.Sub(st.seen) < st.forget {
			continue
		}
		if err := w.Memory.Forget(ctx, a); err != nil {
			w.Log.Error("could not forget a removed app", "app", a.Name, "host", a.Host, "err", err)
			continue
		}
		w.Tell(store.Entry{At: now, App: a, Event: rules.Event{Kind: rules.SawStopped, Why: "removed"}}, "")
		delete(w.apps, a)
	}
}

// surelyBad is how often in a row an app without a check must look bad before it counts
// as down, so that a restart or a new version doesn't.
const surelyBad = 3

func isDown(r rules.Result) bool {
	return r == rules.Bad || r == rules.Restarting
}

// mark records uptime when a mood changed, or when the last mark is getting old. Apps
// without a check are measured by what their host says, though nobody is told.
func (w *Watcher) mark(ctx context.Context, host string, setup Setup, answered bool, now time.Time) {
	moods := map[string]rules.Mood{"": w.reached[host].mood()} // the host itself has no name
	for a, st := range w.apps {
		if a.Host == host && st.seen.Equal(now) {
			moods[a.Name] = st.record.Mood()
		}
	}
	if answered {
		for name, in := range w.unchecked[host] {
			switch {
			case setup.held(rules.App{Host: host, Name: name}, Check{}) != "":
				moods[name] = rules.Unmeasured
			case w.badLooks[host][name] >= surelyBad:
				moods[name] = rules.Down
			case in.Result == rules.Good || isDown(in.Result):
				moods[name] = rules.Up
			default:
				moods[name] = rules.Unmeasured
			}
		}
	}
	if last := w.marked[host]; now.Sub(last.at) < markEvery && maps.Equal(last.moods, moods) {
		return
	}
	if err := w.Memory.Mark(ctx, host, now, moods, markGap); err != nil {
		w.Log.Error("could not save uptime", "host", host, "err", err)
		return
	}
	w.marked[host] = marks{now, moods}
}

// line writes one decision: which app, which host, which check, what, why, what next.
func (w *Watcher) line(e store.Entry, c Check) {
	args := []any{"app", e.App.Name, "host", w.Setup().hostName(e.App.Host), "check", e.Check, "why", e.Why}
	if e.Action != "" {
		args = append(args, "action", e.Action)
	}
	if e.Try > 0 {
		args = append(args, "try", e.Try, "of", c.MaxTries)
	}
	if !e.Until.IsZero() {
		args = append(args, "next", e.Until.Format(time.TimeOnly))
	}
	w.Log.Info(strings.ToUpper(string(e.Kind)), args...)
}

func (s Setup) hostName(id string) string {
	if n := s.HostNames[id]; n != "" {
		return n
	}
	return id
}

func (s Setup) owner(a rules.App, f rules.Facts) (Check, bool) {
	checks := make([]rules.Check, len(s.Checks))
	for i, c := range s.Checks {
		checks[i] = c.Check
	}
	own, ok := rules.Owner(checks, a, f)
	for _, c := range s.Checks {
		if ok && c.ID == own.ID {
			if s.HandsOff[a.Host] || slices.Contains(f.Cannot, c.Policy.Action) {
				c.Policy.Action, c.Policy.StartStopped = "", false
			}
			return c, true
		}
	}
	return Check{Policy: rules.Defaults(), Every: time.Minute, Timeout: time.Minute}, false
}

func (s Setup) held(a rules.App, c Check) string {
	if what := s.Busy[a]; what != "" {
		return what
	}
	return rules.HeldBy(a, c.Check, s.PausedApps, s.Windows)
}
