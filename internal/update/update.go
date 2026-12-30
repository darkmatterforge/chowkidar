package update

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"chowkidar/internal/registry"
	"chowkidar/internal/rules"
	"chowkidar/internal/send"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/watch"
)

const (
	stateKey  = "updates"
	pullLimit = 30 * time.Minute
	keepPast  = 10
	Enough    = 3 // good looks in a row, like everywhere else
)

// Host is what an update needs from a host.
type Host interface {
	ID() string
	Look(ctx context.Context) (map[string]watch.Seen, error)
	One(ctx context.Context, app string) (rules.Reading, error)
	Image(ctx context.Context, app string) (watch.Running, error)
	Pull(ctx context.Context, image, user, password string) error
	Replace(ctx context.Context, app, image string, copyData bool) error
	Keep(ctx context.Context, app string) error
	Undo(ctx context.Context, app string) error
	Tag(ctx context.Context, id, image string) error
	Clean(ctx context.Context, before time.Time, images []string) error
}

// Patient is a host where an update takes longer than on Docker.
type Patient interface{ Patience() time.Duration }

// File keeps the state and the history.
type File interface {
	State(ctx context.Context, key string, out any) (bool, error)
	SaveState(ctx context.Context, key string, v any) error
	Note(ctx context.Context, e store.Entry) error
}

// Updater looks for new images and installs them.
type Updater struct {
	hosts    map[string]Host
	file     File
	settings func() settings.Settings
	say      func(send.Message)
	log      *slog.Logger
	find     func(ctx context.Context, image string, sameTag bool, l registry.Login) (registry.Newest, error)
	pace     time.Duration // between two looks at a new container
	patience time.Duration // for it to become healthy

	mu    sync.Mutex
	state State
	ask   bool // someone wants a look now
	wake  chan struct{}
}

// New reads back what was known.
func New(
	ctx context.Context,
	file File,
	get func() settings.Settings,
	say func(send.Message),
	web http.RoundTripper,
	log *slog.Logger,
	hosts ...Host,
) (*Updater, error) {
	u := &Updater{
		hosts:    map[string]Host{},
		file:     file,
		settings: get,
		say:      say,
		log:      log,
		pace:     5 * time.Second,
		patience: 5 * time.Minute,
		state:    State{Apps: map[string]*App{}},
		wake:     make(chan struct{}, 1),
	}
	u.find = func(ctx context.Context, image string, sameTag bool, l registry.Login) (registry.Newest, error) {
		return registry.Find(ctx, image, sameTag, l, web)
	}
	for _, h := range hosts {
		u.hosts[h.ID()] = h
	}
	_, err := file.State(ctx, stateKey, &u.state)
	return u, err
}

// Busy lists the app that is being updated, so the watcher leaves it alone.
func (u *Updater) Busy() map[rules.App]string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.state.Doing == nil {
		return nil
	}
	return map[rules.App]string{u.state.Doing.App: "it is being updated"}
}

// Apps returns a copy of what is known, by host/app, and the update under way.
func (u *Updater) Apps() (apps map[string]App, doing *Doing, looked time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	apps = map[string]App{}
	for k, a := range u.state.Apps {
		c := *a
		c.Past, c.Database = slices.Clone(a.Past), IsDatabase(a.Image)
		apps[k] = c
	}
	if u.state.Doing != nil {
		d := *u.state.Doing
		doing = &d
	}
	return apps, doing, u.state.Looked
}

// LookNow asks for a look at every image as soon as possible.
func (u *Updater) LookNow() {
	u.mu.Lock()
	u.ask = true
	u.mu.Unlock()
	u.poke()
}

// Install asks for one app to run the given image, which may also be an earlier one. who
// is only for the log.
func (u *Updater) Install(a rules.App, image, who string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	k := u.state.Apps[key(a)]
	if k == nil {
		return errors.New("this image hasn't been checked yet")
	}
	if k.Fixed {
		return errors.New("the host doesn't allow Chowkidar to change this app")
	}
	if d := u.state.Doing; image == k.Image && k.New != image || k.Approved == image || d != nil && d.App == a && d.To == image {
		return nil // it runs that already, or someone pressed twice
	}
	u.log.Info("UPDATE ASKED", "app", a.Name, "host", u.settings().HostName(a.Host), "to", image, "by", who)
	k.Approved, k.UseID = image, ""
	u.poke()
	return nil
}

// Back asks for an app to run again what a change replaced, and leaves the version it
// has now alone from then on. n counts from the latest change.
func (u *Updater) Back(ctx context.Context, a rules.App, n int) error {
	h := u.hosts[a.Host]
	if h == nil {
		return errors.New("its host isn't connected")
	}
	run, err := h.Image(ctx, a.Name)
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	k := u.state.Apps[key(a)]
	if k == nil || n < 0 || n >= len(k.Past) {
		return errors.New("that version is no longer available")
	}
	k.Approved, k.UseID = k.Past[n].From, ""
	if k.Past[n].From == run.Name {
		k.UseID = k.Past[n].OldID // the same tag means something else by now
	}
	k.Skipped = append(k.Skipped, run.Digests...)
	u.poke()
	return nil
}

// Skip leaves the versions that were found alone, until there is another.
func (u *Updater) Skip(ctx context.Context, a rules.App) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	k := u.state.Apps[key(a)]
	if k == nil {
		return errors.New("this image hasn't been checked yet")
	}
	for _, v := range []string{k.Digest, k.Bigger} {
		if v != "" {
			k.Skipped = append(k.Skipped, v)
		}
	}
	k.New, k.Digest, k.Bigger = "", "", ""
	u.save(ctx)
	return nil
}

func (u *Updater) poke() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

// Lines are for the daily summary.
func (u *Updater) Lines() (out []string) {
	apps, _, _ := u.Apps()
	ready, big := 0, 0
	for _, a := range apps {
		if a.New != "" {
			ready++
		}
		if a.Bigger != "" {
			big++
		}
		for _, c := range a.Past {
			if time.Since(c.At) < 24*time.Hour && !c.Back {
				out = append(out, "Updated to "+c.To)
			}
		}
	}
	slices.Sort(out)
	if ready > 0 {
		out = append(out, fmt.Sprintf("%d updates available", ready))
	}
	if big > 0 {
		out = append(out, fmt.Sprintf("%d major updates require approval", big))
	}
	return out
}

// Run works until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	u.putRight(ctx)
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		u.turn(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-u.wake:
		}
	}
}

// putRight undoes an update that a restart cut short.
func (u *Updater) putRight(ctx context.Context) {
	d := u.state.Doing
	if d == nil {
		return
	}
	u.finish(ctx, *d, errors.New("interrupted by a restart of Chowkidar"))
}

// turn does whatever is due: a look, and then the installs.
func (u *Updater) turn(ctx context.Context, now time.Time) {
	s := u.settings()
	u.mu.Lock()
	every := time.Duration(s.Updates.LookEvery)
	look := u.ask || every > 0 && now.Sub(u.state.Looked) >= every
	u.ask = false
	u.mu.Unlock()
	if look {
		u.look(ctx, s, now)
	}
	for _, d := range u.due(s, now) {
		if ctx.Err() != nil {
			return
		}
		u.install(ctx, d, s)
	}
}

// look asks about every app's image. Apps that share an image share the answer.
func (u *Updater) look(ctx context.Context, s settings.Settings, now time.Time) {
	type answer struct {
		n   registry.Newest
		err error
	}
	known, seen := map[string]answer{}, map[string]bool{}
	answered := map[string]bool{}
	for id, h := range u.hosts {
		apps, err := h.Look(ctx)
		if err != nil {
			continue // the watcher already says it is offline
		}
		answered[id] = true
		for _, name := range slices.Sorted(maps.Keys(apps)) {
			run, err := h.Image(ctx, name)
			if err != nil {
				continue
			}
			k := key(rules.App{Host: id, Name: name})
			seen[k] = true
			a, ok := known[run.Name]
			if !ok && s.Updates.Apps[k] != "ignore" {
				a.n, a.err = u.find(ctx, run.Name, s.Updates.SameTag, login(run.Name, s))
				known[run.Name] = a
			}
			if ctx.Err() != nil {
				return
			}
			u.learn(k, run, a.n, a.err, s.Updates.Apps[k] == "ignore", now)
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for k := range u.state.Apps {
		if !seen[k] && answered[appOf(k).Host] {
			delete(u.state.Apps, k)
		}
	}
	u.state.Looked = now
	u.save(ctx)
}

func login(image string, s settings.Settings) registry.Login {
	host, err := registry.Host(image)
	if err != nil {
		return registry.Login{}
	}
	for _, r := range s.Registries {
		if registry.Same(r.Address, host) {
			return registry.Login{User: r.User, Password: r.Password.Reveal(), SkipVerify: r.SkipVerify}
		}
	}
	return registry.Login{}
}

func (u *Updater) learn(k string, run watch.Running, n registry.Newest, err error, ignore bool, now time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	a := u.state.Apps[k]
	if a == nil {
		a = &App{}
		u.state.Apps[k] = a
	}
	a.Image, a.Trouble, a.NoLogin, a.Keeper, a.Fixed = run.Name, "", "", run.Keeper, run.Fixed
	if ignore {
		a.New, a.Bigger, a.Digest = "", "", ""
		return
	}
	if err != nil {
		a.Trouble = err.Error()
		if errors.Is(err, registry.ErrNoLogin) {
			a.NoLogin, _ = registry.Host(run.Name)
		}
		return
	}
	to, err := registry.With(run.Name, n.Tag)
	if err != nil {
		a.Trouble = err.Error()
		return
	}
	a.Bigger = ""
	if n.Bigger != "" {
		a.Bigger, _ = registry.With(run.Name, n.Bigger)
	}
	if slices.Contains(a.Skipped, a.Bigger) {
		a.Bigger = ""
	}
	if slices.Contains(run.Digests, n.Digest) || slices.Contains(a.Skipped, n.Digest) {
		a.New, a.Digest = "", ""
		return
	}
	if a.Digest != n.Digest {
		a.New, a.Digest, a.Seen = to, n.Digest, now
	}
}

// due lists the installs to do now, databases last.
func (u *Updater) due(s settings.Settings, now time.Time) (out []Doing) {
	zone, err := time.LoadLocation(s.Server.ScheduleZone)
	if err != nil {
		zone = time.UTC
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	at := round(s.Updates, zone, now)
	if u.state.Installed.IsZero() {
		u.state.Installed = now // a new install doesn't begin by changing things
		u.save(context.Background())
	}
	scheduled := at.After(u.state.Installed)
	for _, k := range slices.Sorted(maps.Keys(u.state.Apps)) {
		a := u.state.Apps[k]
		if to := a.next(k, s.Updates, scheduled, now); to != "" && u.hosts[appOf(k).Host] != nil {
			d := Doing{App: appOf(k), From: a.Image, To: to}
			if to == a.Approved {
				d.UseID = a.UseID
			}
			out = append(out, d)
		}
	}
	if scheduled {
		u.state.Installed = now
		u.save(context.Background())
	}
	slices.SortStableFunc(out, func(a, b Doing) int { return rank(a) - rank(b) })
	return out
}

func rank(d Doing) int {
	if IsDatabase(d.From) {
		return 1
	}
	return 0
}

// install does one update from start to end. A stop of Chowkidar in the middle is put
// right at the next start.
func (u *Updater) install(ctx context.Context, d Doing, s settings.Settings) {
	h := u.hosts[d.App.Host]
	u.mu.Lock()
	if a := u.state.Apps[key(d.App)]; a != nil {
		a.Approved, a.UseID = "", "" // once is enough, whatever comes of it
	}
	u.mu.Unlock()
	run, err := h.Image(ctx, d.App.Name)
	if err != nil {
		u.log.Error("UPDATE", "app", d.App.Name, "err", err)
		return
	}
	d.OldID, d.Since = run.ID, time.Now()
	if err := u.fetch(ctx, h, d, s); err != nil {
		u.failed(ctx, d, fmt.Errorf("the new image couldn't be downloaded: %w", err), true)
		return
	}
	u.setDoing(ctx, &d)
	u.log.Info("UPDATING", "app", d.App.Name, "host", s.HostName(d.App.Host), "from", d.From, "to", d.To)
	err = h.Replace(ctx, d.App.Name, d.To, IsDatabase(d.From))
	if err == nil && !s.Updates.KeepBroken {
		err = u.settle(ctx, h, d.App.Name)
	}
	if ctx.Err() != nil {
		return // stopping: Doing stays, so the next start undoes it
	}
	u.finish(ctx, d, err)
}

// fetch gets the new image onto the host.
func (u *Updater) fetch(ctx context.Context, h Host, d Doing, s settings.Settings) error {
	if d.UseID != "" {
		return h.Tag(ctx, d.UseID, d.To)
	}
	ctx, cancel := context.WithTimeout(ctx, pullLimit)
	defer cancel()
	l := login(d.To, s)
	return h.Pull(ctx, d.To, l.User, l.Password)
}

// settle waits until the new container has been healthy a few times in a row.
func (u *Updater) settle(ctx context.Context, h Host, app string) error {
	patience, good, bad, why := u.patience, 0, 0, "it didn't become healthy in time"
	if p, ok := h.(Patient); ok {
		patience = p.Patience()
	}
	for end := time.Now().Add(patience); time.Now().Before(end); {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(u.pace):
		}
		in, err := h.One(ctx, app)
		switch {
		case err != nil:
			continue
		case in.Result == rules.Good:
			good, bad = good+1, 0
		case in.Result == rules.Starting:
			good, bad = 0, 0
		default:
			good, bad, why = 0, bad+1, in.Why
		}
		u.passed(good)
		if good >= Enough {
			return nil
		}
		if bad >= Enough {
			break
		}
	}
	return errors.New(why)
}

// passed lets the page show how far the update under way is.
func (u *Updater) passed(n int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.state.Doing != nil {
		u.state.Doing.Passed = n
	}
}

// finish keeps the new container, or puts the old one back.
func (u *Updater) finish(ctx context.Context, d Doing, broke error) {
	ctx = context.WithoutCancel(ctx)
	h := u.hosts[d.App.Host]
	if h == nil {
		return // its host was taken out of the settings
	}
	if broke == nil {
		if err := h.Keep(ctx, d.App.Name); err != nil {
			u.log.Warn("the old container is still there", "app", d.App.Name, "err", err)
		}
		u.done(ctx, d, Change{From: d.From, To: d.To, OldID: d.OldID, At: time.Now()})
		return
	}
	if err := h.Undo(ctx, d.App.Name); err != nil {
		broke = fmt.Errorf("%w. The rollback also failed: %w", broke, err)
		u.say(
			send.Message{
				Title: d.App.Name + " needs attention",
				Text:  "Its update to " + d.To + " failed: " + broke.Error() + ".",
				Tone:  send.Bad,
			},
		)
	}
	u.failed(ctx, d, broke, false)
}

// failed records an update that didn't happen. again says it may be tried next time.
func (u *Updater) failed(ctx context.Context, d Doing, why error, again bool) {
	u.say(
		send.Message{
			Title: d.App.Name + " update rolled back",
			Text:  "The update to " + d.To + " failed: " + why.Error() + ".",
			Tone:  send.Info,
		},
	)
	u.done(ctx, d, Change{From: d.From, To: d.To, At: time.Now(), Back: true, Again: again, Why: why.Error()})
}

func (u *Updater) done(ctx context.Context, d Doing, c Change) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state.Doing = nil
	a := u.state.Apps[key(d.App)]
	if a == nil {
		a = &App{Image: d.From}
		u.state.Apps[key(d.App)] = a
	}
	a.Past = append([]Change{c}, a.Past[:min(len(a.Past), keepPast-1)]...)
	e := store.Entry{At: c.At, App: d.App, Event: rules.Event{Kind: rules.Updated, Why: d.From + " to " + d.To}}
	if c.Back {
		e.Kind, e.Why = rules.WentBack, d.To+": "+c.Why
		if !c.Again {
			a.Failed = a.Digest
		}
	} else {
		a.Image, a.New, a.Digest = d.To, "", ""
		if a.Bigger == d.To {
			a.Bigger = ""
		}
		u.state.Old = append(u.state.Old, OldImage{Host: d.App.Host, ID: d.OldID, At: c.At})
	}
	u.log.Info(strings.ToUpper(string(e.Kind)), "app", d.App.Name, "host", u.settings().HostName(d.App.Host), "why", e.Why)
	if err := u.file.Note(ctx, e); err != nil {
		u.log.Error("could not save the update", "err", err)
	}
	u.save(ctx)
}

func (u *Updater) setDoing(ctx context.Context, d *Doing) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state.Doing = d
	u.save(ctx)
}

// Tidy removes old images and data copies that have been kept long enough.
func (u *Updater) Tidy(ctx context.Context, now time.Time) {
	before := now.Add(-time.Duration(u.settings().Updates.KeepOld))
	u.mu.Lock()
	gone := map[string][]string{}
	u.state.Old = slices.DeleteFunc(u.state.Old, func(o OldImage) bool {
		if o.At.After(before) {
			return false
		}
		gone[o.Host] = append(gone[o.Host], o.ID)
		return true
	})
	u.save(ctx)
	u.mu.Unlock()
	for id, h := range u.hosts {
		if err := h.Clean(ctx, before, gone[id]); err != nil {
			u.log.Warn("could not tidy up after updates", "host", u.settings().HostName(id), "err", err)
		}
	}
}

// save is called with the lock held.
func (u *Updater) save(ctx context.Context) {
	if err := u.file.SaveState(context.WithoutCancel(ctx), stateKey, u.state); err != nil {
		u.log.Error("could not save the updates", "err", err)
	}
}
