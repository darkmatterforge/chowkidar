package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"chowkidar/internal/act"
	"chowkidar/internal/docker"
	"chowkidar/internal/kube"
	"chowkidar/internal/logfile"
	"chowkidar/internal/maintenance"
	"chowkidar/internal/measure"
	"chowkidar/internal/press"
	"chowkidar/internal/probe"
	"chowkidar/internal/registry"
	"chowkidar/internal/rules"
	"chowkidar/internal/script"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/tell"
	"chowkidar/internal/update"
	"chowkidar/internal/watch"
	"chowkidar/internal/web"
	"chowkidar/ui"
)

const (
	tidyEvery = time.Hour
	keepPast  = 7 * 24 * time.Hour // a maintenance window that is over
)

// engine is everything that works together, set up for one version of the settings.
type engine struct {
	file   *store.Store
	keep   *settings.Keeper
	logs   string
	front  *web.Front
	first  bool
	only   bool      // WATCH_ONLY: nothing is done or sent by itself
	begins time.Time // when it starts looking; only the first engine waits

	log     *slog.Logger
	client  *http.Client
	hosts   []host
	outside *probe.Outside
	voice   *tell.Runner
	updates *update.Updater
	meter   measure.Meter
	does    act.Doer
	watcher *watch.Watcher

	releases *releases
}

// run works until ctx ends or the settings need a fresh engine.
func (e *engine) run(ctx context.Context) error {
	s := e.keep.Get()
	out := io.Writer(os.Stdout)
	if s.Data.LogToFile {
		file := logfile.New(e.logs, time.Duration(s.Data.KeepLogs))
		defer func() { _ = file.Close() }()
		out = &both{file: file}
	}
	e.log = logger(out, s.Data.LogLevel)
	if err := e.build(ctx, s); err != nil {
		return err
	}
	defer func() {
		for _, d := range e.hosts {
			_ = d.Close()
		}
	}()

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var parts sync.WaitGroup
	parts.Go(func() { e.voice.Run(ctx) })
	parts.Go(func() { e.work(ctx, s) })
	parts.Go(func() { e.restless(ctx, s, stop) })
	parts.Wait()
	e.log.Info("STOPPED")
	return nil
}

// work starts watching, after the delay a person set for a machine that is starting up.
func (e *engine) work(ctx context.Context, s settings.Settings) {
	e.log.Info("STARTED", "version", version, "hosts", len(e.hosts), "checks", len(s.Checks), "watch-only", e.only)
	if e.first {
		e.voice.Started()
		if s.Server.StartDelay > 0 {
			e.log.Info("WAITING before the first look", "for", time.Duration(s.Server.StartDelay))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(e.begins)):
		}
	}
	var parts sync.WaitGroup
	parts.Go(func() { e.updates.Run(ctx) })
	parts.Go(func() { e.watcher.Run(ctx) })
	parts.Go(func() { e.meter.Run(ctx) })
	parts.Go(func() { e.tidy(ctx) })
	parts.Go(func() { e.releases.run(ctx) })
	parts.Go(func() { e.buttons().Run(ctx) })
	parts.Wait()
}

// follow is what this copy lives by: the settings as saved, or without anything it would
// do by itself when it may only watch.
func (e *engine) follow() settings.Settings {
	if e.only {
		return e.keep.Get().WatchOnly()
	}
	return e.keep.Get()
}

// buttons restarts an app when someone presses the button in a Telegram message.
func (e *engine) buttons() press.Listener {
	return press.Listener{
		Settings: e.follow, Web: e.client.Transport, Log: e.log,
		Needing: func() (out []rules.App) {
			apps, _ := e.watcher.Snapshot()
			for _, a := range apps {
				if a.Record.State == rules.NeedsYou && a.App.Host != settings.Outside {
					out = append(out, a.App)
				}
			}
			return out
		},
		Restart: func(ctx context.Context, a rules.App, who string) error {
			return e.watcher.Press(ctx, a, "restart", who)
		},
	}
}

// restless ends this engine once settings changed that it was built with. An update
// that is under way finishes first.
func (e *engine) restless(ctx context.Context, was settings.Settings, stop func()) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		same := reflect.DeepEqual(builtFrom(e.keep.Get()), builtFrom(was))
		if !same && len(e.updates.Busy()) == 0 {
			e.log.Info("SETTINGS CHANGED, so starting afresh")
			stop()
			return
		}
	}
}

// builtFrom picks the settings that only a fresh engine takes in.
func builtFrom(s settings.Settings) any {
	d, v := s.Data, s.Server
	return []any{s.Hosts, d.LogLevel, d.LogToFile, d.KeepLogs, v.SideBySide, v.WebTimeout, v.IdleConns, v.IdlePerHost, v.IdleFor}
}

func (e *engine) build(ctx context.Context, s settings.Settings) (err error) {
	if e.first && s.Server.StartDelay > 0 {
		e.begins = time.Now().Add(time.Duration(s.Server.StartDelay))
	}
	e.client = client(s.Server)
	e.hosts = connect(s, e.log)
	e.releases = &releases{client: e.client, address: latestRelease}
	e.outside = probe.NewOutside(settings.Outside, func() []probe.Check { return e.keep.Get().Probes() }, e.client, e.file)
	e.does = act.Doer{Hosts: map[string]act.Host{}}
	e.meter = measure.Meter{Outside: e.outside, Memory: e.file, Log: e.log}
	hosts, updatable := []watch.Host{e.outside}, []update.Host{}
	for _, h := range e.hosts {
		hosts, updatable, e.meter.Hosts = append(hosts, h), append(updatable, h), append(e.meter.Hosts, h)
		e.does.Hosts[h.ID()] = h
	}
	if e.voice, err = tell.NewRunner(ctx, e.file, e.follow, e.client, e.log); err != nil {
		return err
	}
	if e.updates, err = update.New(ctx, e.file, e.follow, e.voice.Say, e.client.Transport, e.log, updatable...); err != nil {
		return err
	}
	e.voice.More = e.updates.Lines
	e.watcher = watch.New(e.file, e.does, func() watch.Setup {
		now := e.follow().Watch(time.Now())
		now.Busy = e.updates.Busy()
		return now
	}, e.log, e.voice.Hear, s.Server.SideBySide, hosts...)
	if err := e.watcher.Load(ctx); err != nil {
		return err
	}
	pages, err := web.New(ctx, web.Parts{
		Settings: e.keep, File: e.file, Watcher: e.watcher, Outside: e.outside, Voice: e.voice, Updates: e.updates,
		Web: e.client, Log: e.log, Version: version, Newer: e.releases.newer, Begins: e.begins, WatchOnly: e.only, Pages: ui.Pages(), TryHost: tryHost, TryScript: e.tryScript,
		TryRegistry: func(ctx context.Context, r settings.Registry) error {
			return registry.Try(ctx, r.Address, registry.Login{User: r.User, Password: r.Password.Reveal(), SkipVerify: r.SkipVerify}, e.client.Transport)
		},
	})
	if err != nil {
		return err
	}
	e.front.Use(pages.Handler())
	return nil
}

// tidy removes what has been kept long enough.
func (e *engine) tidy(ctx context.Context) {
	t := time.NewTicker(tidyEvery)
	defer t.Stop()
	for {
		now := time.Now()
		if n, err := e.file.Prune(ctx, now.Add(-time.Duration(e.keep.Get().Data.KeepHistory))); err != nil {
			e.log.Error("could not remove old history", "err", err)
		} else if n > 0 {
			e.log.Info("REMOVED old history", "lines", n)
		}
		e.updates.Tidy(ctx, now)
		if err := e.dropPastWindows(ctx, now); err != nil {
			e.log.Error("could not remove past maintenance windows", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// dropPastWindows removes windows that were for one time only, a while after it.
func (e *engine) dropPastWindows(ctx context.Context, now time.Time) error {
	past := func(w maintenance.Window) bool { return w.Single != nil && now.Sub(w.Single.End) > keepPast }
	if !slices.ContainsFunc(e.keep.Get().Windows, past) {
		return nil
	}
	return e.keep.Change(ctx, func(s *settings.Settings) error {
		s.Windows = slices.DeleteFunc(s.Windows, past)
		return nil
	})
}

// host is a Docker host or a Kubernetes cluster, for everything that works with one.
type host interface {
	watch.Host
	update.Host
	act.Host
	Usage(ctx context.Context) (map[string]watch.Usage, error)
	Name(ctx context.Context) (string, error)
	Close() error
}

func open(h settings.Host) (host, error) {
	if h.Kind == settings.Kubernetes {
		return kube.New(clusterConfig(h))
	}
	return docker.New(dockerConfig(h))
}

// connect prepares every host that is turned on.
func connect(s settings.Settings, log *slog.Logger) (out []host) {
	for _, h := range s.Hosts {
		if h.Off {
			continue
		}
		d, err := open(h)
		if err != nil {
			log.Error("this host is left out until its settings are fixed", "host", h.Name, "err", err)
			continue
		}
		out = append(out, d)
	}
	return out
}

func dockerConfig(h settings.Host) docker.Config {
	self, _ := os.Hostname() // in a container, the start of its own ID
	return docker.Config{
		ID: h.ID, Name: h.Name, Address: h.Address, CA: h.CA.Reveal(), Cert: h.Cert.Reveal(), Key: h.Key.Reveal(), SkipVerify: h.SkipVerify,
		SelfID: self, Every: time.Duration(h.LookEvery), Timeout: time.Duration(h.LookTimeout),
	}
}

func clusterConfig(h settings.Host) kube.Config {
	self, _ := os.Hostname() // in a cluster, the name of its own pod
	return kube.Config{
		ID: h.ID, Name: h.Name, Address: h.Address, Token: h.Token.Reveal(), CA: h.CA.Reveal(), Cert: h.Cert.Reveal(), Key: h.Key.Reveal(), SkipVerify: h.SkipVerify,
		Namespaces: h.Namespaces, TakeOver: h.TakeOver, SelfPod: self, Every: time.Duration(h.LookEvery), Timeout: time.Duration(h.LookTimeout),
	}
}

// tryScript gives a script the facts of the real container, or made-up ones.
func (e *engine) tryScript(ctx context.Context, a rules.App, text string) (script.Result, error) {
	list, _ := e.watcher.Snapshot()
	for _, s := range list {
		if s.App == a {
			return e.does.Try(ctx, a, s.Facts, text)
		}
	}
	return e.does.Try(ctx, rules.App{Host: settings.Local, Name: "example"}, rules.Facts{ID: "example"}, text)
}

func tryHost(ctx context.Context, h settings.Host) (int, error) {
	d, err := open(h)
	if err != nil {
		return 0, err
	}
	defer func() { _ = d.Close() }()
	apps, err := d.Look(ctx)
	return len(apps), err
}

// client is for everything Chowkidar asks for over the web.
func client(s settings.Server) *http.Client {
	return &http.Client{Timeout: time.Duration(s.WebTimeout), Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, MaxIdleConns: s.IdleConns, MaxIdleConnsPerHost: s.IdlePerHost, IdleConnTimeout: time.Duration(s.IdleFor),
	}}
}

func logger(out io.Writer, name string) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(name)) // checked when it was saved
	return slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level}))
}

// both writes the log to the screen and to a file. A full disk mustn't silence the screen.
type both struct {
	file io.Writer
	once sync.Once
}

func (b *both) Write(p []byte) (int, error) {
	if _, err := b.file.Write(p); err != nil {
		b.once.Do(func() { slog.Warn("the log file can't be written", "err", err) })
	}
	return os.Stdout.Write(p)
}
