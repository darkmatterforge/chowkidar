// Chowkidar watches your apps and fixes what it can.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // the image has no zone files

	"chowkidar/internal/docker"
	"chowkidar/internal/legacy"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/web"
)

const askName = 3 * time.Second // for Docker to say what its machine is called

// version is set when it is built.
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		slog.Error("Chowkidar can't go on", "err", err)
		os.Exit(1)
	}
}

// run opens what is saved, and keeps an engine going until ctx ends. A change to the
// hosts, the server or the log starts a fresh engine; all else is picked up live.
func run(ctx context.Context, getenv func(string) string) (err error) {
	dir := getenv("APP_PATH")
	if dir == "" {
		dir = "/config"
	}
	data := filepath.Join(dir, "data")
	if err := os.MkdirAll(data, 0o750); err != nil {
		return err
	}
	pass, err := secret.Passphrase(getenv("CHOWKIDAR_SECRET_KEY"), filepath.Join(data, "secret.key"))
	if err != nil {
		return fmt.Errorf("the key for the settings: %w", err)
	}
	box, err := secret.NewBox(pass)
	if err != nil {
		return err
	}
	file, err := store.Open(ctx, filepath.Join(data, "chowkidar.db"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	keep, err := load(ctx, dir, getenv, file, box)
	if err != nil {
		return err
	}
	if err := obey(ctx, keep, getenv); err != nil {
		return err
	}
	port := getenv("APP_PORT")
	if port == "" {
		port = "8080"
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	front, served := &web.Front{}, make(chan error, 1)
	go func() {
		defer stop() // without its page there is no point going on
		served <- front.Run(ctx, ":"+port)
	}()
	begins := time.Now().Add(time.Duration(keep.Get().Server.StartDelay))
	for first := true; ctx.Err() == nil; first = false {
		e := &engine{
			file:   file,
			keep:   keep,
			logs:   filepath.Join(dir, "logs"),
			front:  front,
			first:  first,
			begins: begins,
			only:   getenv("WATCH_ONLY") == "true",
		}
		if err := e.run(ctx); err != nil {
			return err
		}
	}
	return <-served
}

// load reads the settings. The first time, it brings an old setup across, or starts
// with the defaults when there is none, and adds the cluster that the environment names.
func load(ctx context.Context, dir string, getenv func(string) string, file *store.Store, box *secret.Box) (*settings.Keeper, error) {
	keep, ok, err := settings.Load(ctx, file, box)
	if err != nil || ok {
		return keep, err
	}
	cluster, err := namedCluster(getenv)
	if err != nil {
		return nil, err
	}
	old := legacy.Found(dir, getenv)
	if old {
		if keep, err = bringAcross(ctx, dir, getenv, file, box); err != nil {
			return nil, err
		}
	}
	err = keep.Change(ctx, func(s *settings.Settings) error {
		switch at := getenv("DOCKER_HOST"); {
		case old: // its hosts came across
		case at != "":
			s.Hosts[0].Address = at
		case inCluster(getenv):
			s.Hosts[0] = settings.OwnCluster()
		}
		if cluster != nil {
			s.Hosts = append(s.Hosts, *cluster)
		}
		return nil
	})
	return keep, errors.Join(err, nameHost(ctx, keep))
}

// bringAcross reads a setup from before 1.0, and says in the log what is different now.
func bringAcross(
	ctx context.Context,
	dir string,
	getenv func(string) string,
	file *store.Store,
	box *secret.Box,
) (*settings.Keeper, error) {
	began := time.Now()
	notes, err := legacy.Import(ctx, dir, getenv, file, box)
	if err != nil {
		return nil, fmt.Errorf("your setup from before 1.0 couldn't be brought across, and nothing was changed: %w", err)
	}
	slog.Info("IMPORTED your setup from before 1.0", "took", time.Since(began).Round(time.Millisecond))
	for _, n := range notes {
		slog.Info("IMPORTED", "note", n)
	}
	keep, _, err := settings.Load(ctx, file, box)
	return keep, err
}

// namedCluster is the Kubernetes cluster that the environment asks for, or nil.
func namedCluster(getenv func(string) string) (*settings.Host, error) {
	at := getenv("CLUSTER_ADDRESS")
	if at == "" {
		return nil, nil
	}
	ca, err := base64.StdEncoding.DecodeString(getenv("CLUSTER_CA"))
	if err != nil {
		return nil, fmt.Errorf("CLUSTER_CA must be base64, as it is in a kubeconfig: %w", err)
	}
	h := settings.OwnCluster()
	h.ID, h.Address, h.Token, h.CA = "cluster", at, secret.Text(getenv("CLUSTER_TOKEN")), secret.Text(ca)
	return &h, nil
}

// inCluster says whether Chowkidar runs as a pod that wasn't given a Docker socket.
func inCluster(getenv func(string) string) bool {
	_, err := os.Stat("/var/run/docker.sock")
	return err != nil && getenv("KUBERNETES_SERVICE_HOST") != ""
}

// nameHost calls the first host what its machine is called, such as Tower. When Docker
// doesn't answer, the name stays as it is for a person to change.
func nameHost(ctx context.Context, keep *settings.Keeper) error {
	first := keep.Get().Hosts[0]
	if first.Kind == settings.Kubernetes {
		return nil // a cluster has no name of its own
	}
	d, err := docker.New(docker.Config{Name: first.Name, Address: first.Address})
	if err != nil {
		return nil //nolint:nilerr // a wrong address is shown on the Hosts page
	}
	defer func() { _ = d.Close() }()
	ctx, stop := context.WithTimeout(ctx, askName)
	defer stop()
	name, err := d.Name(ctx)
	if err != nil || name == "" {
		return nil //nolint:nilerr // an offline host is not an error
	}
	return keep.Change(context.WithoutCancel(ctx), func(s *settings.Settings) error {
		s.Hosts[0].Name = name
		return nil
	})
}
