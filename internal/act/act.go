// Package act carries out what the watcher decides: Docker's own actions on the right
// host, and people's scripts.
package act

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"chowkidar/internal/rules"
	"chowkidar/internal/script"
	"chowkidar/internal/watch"
)

// Docker is a host that can start, stop and restart containers.
type Docker interface {
	Act(ctx context.Context, app, action string) error
	Environment() []string // what a script needs to reach it with the docker command
}

// Doer finds the host for each action.
type Doer struct{ Hosts map[string]Docker }

const saved = 4 << 10 // of what a script printed, in the history

// Do runs one action. For something outside Docker, a restart is of the container its
// check names.
func (d Doer) Do(ctx context.Context, a rules.App, f rules.Facts, c watch.Check, action string) (said string, err error) {
	if action == "script" {
		r, err := d.run(ctx, c.Script, a, f)
		if err == nil && r.Code != 0 {
			err = errors.New("the script ended with code " + strconv.Itoa(r.Code) + ": " + r.Last())
		}
		return r.Tail(saved), err
	}
	if c.FixApp.Name != "" {
		a = c.FixApp
	}
	h := d.Hosts[a.Host]
	if h == nil {
		return "", fmt.Errorf("there is no Docker host to %s it on", action)
	}
	return "", h.Act(ctx, a.Name, action)
}

// Judge runs a health script: code 0 is healthy. A script that can't run says nothing
// about the app, so it never causes a restart.
func (d Doer) Judge(ctx context.Context, a rules.App, f rules.Facts, c watch.Check) rules.Reading {
	r, err := d.run(ctx, c.HealthScript, a, f)
	switch {
	case err != nil:
		return rules.Reading{Result: rules.CantTell, Why: "the health script: " + err.Error()}
	case r.Code == 0:
		return rules.Reading{Result: rules.Good, Why: "healthy"}
	case r.Last() != "":
		return rules.Reading{Result: rules.Bad, Why: r.Last()}
	}
	return rules.Reading{Result: rules.Bad, Why: "its health script ended with code " + strconv.Itoa(r.Code)}
}

// Try runs a script as it would for one app, with DRY_RUN=1 so that it only says what
// it would do.
func (d Doer) Try(ctx context.Context, a rules.App, f rules.Facts, text string) (script.Result, error) {
	return d.run(ctx, text, a, f, "DRY_RUN=1")
}

// run gives a script the container's ID and name, in the order it always had.
func (d Doer) run(ctx context.Context, text string, a rules.App, f rules.Facts, env ...string) (script.Result, error) {
	if h := d.Hosts[a.Host]; h != nil {
		env = append(env, h.Environment()...)
	}
	return script.Run(ctx, text, env, f.ID, a.Name)
}
