// Chowkidar watches your apps and fixes what it can.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // the image has no zone files

	"chowkidar/internal/act"
	"chowkidar/internal/docker"
	"chowkidar/internal/legacy"
	"chowkidar/internal/probe"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/tell"
	"chowkidar/internal/watch"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		slog.Error("Chowkidar can't go on", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string) (err error) {
	dir := getenv("APP_PATH")
	if dir == "" {
		dir = "/config"
	}
	pass, err := secret.Passphrase(getenv("CHOWKIDAR_SECRET_KEY"), filepath.Join(dir, "data", "secret.key"))
	if err != nil {
		return fmt.Errorf("the key for the settings: %w", err)
	}
	box, err := secret.NewBox(pass)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o750); err != nil {
		return err
	}
	file, err := store.Open(ctx, filepath.Join(dir, "data", "chowkidar.db"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()

	keep, err := load(ctx, dir, getenv, file, box)
	if err != nil {
		return err
	}
	s := keep.Get()
	log, client := logger(s.Data), web(s.Server)
	dockers := connect(s)
	outside := probe.NewOutside(settings.Outside, func() []probe.Check { return keep.Get().Probes() }, client)
	hosts, does := []watch.Host{outside}, act.Doer{Hosts: map[string]act.Docker{}}
	for _, h := range dockers {
		hosts, does.Hosts[h.ID()] = append(hosts, h), h
	}
	voice, err := tell.NewRunner(ctx, file, keep.Get, client, log)
	if err != nil {
		return err
	}
	w := watch.New(file, does, func() watch.Setup { return keep.Get().Watch(time.Now()) }, log, voice.Hear, s.Server.SideBySide, hosts...)
	if err := w.Load(ctx); err != nil {
		return err
	}
	log.Info("STARTED", "hosts", len(dockers), "checks", len(s.Checks), "delay", time.Duration(s.Server.StartDelay))
	select {
	case <-ctx.Done():
		return nil
	case <-time.After(time.Duration(s.Server.StartDelay)):
	}
	voice.Started()
	var parts sync.WaitGroup
	parts.Go(func() { w.Run(ctx) })
	parts.Go(func() { voice.Run(ctx) })
	parts.Wait()
	log.Info("STOPPED")
	return nil
}

// load reads the settings. The first time, it brings an old setup across, or starts
// with the defaults when there is none.
func load(ctx context.Context, dir string, getenv func(string) string, file *store.Store, box *secret.Box) (*settings.Keeper, error) {
	keep, ok, err := settings.Load(ctx, file, box)
	if err != nil || ok {
		return keep, err
	}
	if !legacy.Found(dir) {
		return keep, keep.Change(ctx, func(*settings.Settings) error { return nil })
	}
	began := time.Now()
	notes, err := legacy.Import(ctx, dir, getenv, file, box)
	if err != nil {
		return nil, fmt.Errorf("your setup from before 1.0 couldn't be brought across, and nothing was changed: %w", err)
	}
	slog.Info("IMPORTED your setup from before 1.0", "took", time.Since(began).Round(time.Millisecond))
	for _, n := range notes {
		slog.Info("IMPORTED", "note", n)
	}
	keep, _, err = settings.Load(ctx, file, box)
	return keep, err
}

// connect prepares every Docker host that is turned on.
func connect(s settings.Settings) (out []*docker.Host) {
	self, _ := os.Hostname() // in a container, the start of its own ID
	for _, h := range s.Hosts {
		if h.Off {
			continue
		}
		d, err := docker.New(docker.Config{
			ID: h.ID, Name: h.Name, Address: h.Address, CA: h.CA.Reveal(), Cert: h.Cert.Reveal(), Key: h.Key.Reveal(), SkipVerify: h.SkipVerify,
			SelfID: self, Every: time.Duration(h.LookEvery), Timeout: time.Duration(h.LookTimeout),
		})
		if err != nil {
			slog.Error("this Docker host is left out until its settings are fixed", "host", h.Name, "err", err)
			continue
		}
		out = append(out, d)
	}
	return out
}

// web is the client for everything Chowkidar asks for over the web.
func web(s settings.Server) *http.Client {
	return &http.Client{Timeout: time.Duration(s.WebTimeout), Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, MaxIdleConns: s.IdleConns, MaxIdleConnsPerHost: s.IdlePerHost, IdleConnTimeout: time.Duration(s.IdleFor),
	}}
}

func logger(d settings.Data) *slog.Logger {
	var level slog.Level
	_ = level.UnmarshalText([]byte(d.LogLevel)) // checked when it was saved
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}
