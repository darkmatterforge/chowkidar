// Package measure notes, every few minutes, what each container uses and how fast
// everything else answers, for the charts on an app's page.
package measure

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"chowkidar/internal/docker"
	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

const (
	every = 5 * time.Minute
	limit = time.Minute // for one host to answer
)

// Host is a Docker host that knows what its containers use.
type Host interface {
	ID() string
	Usage(ctx context.Context) (map[string]docker.Usage, error)
}

// Answers gives the last answer of every check outside Docker.
type Answers interface {
	Answers() map[string]probe.Answer
}

// Memory keeps the points.
type Memory interface {
	Measure(ctx context.Context, points map[rules.App]store.Point) error
}

// Meter measures everything.
type Meter struct {
	Hosts   []Host
	Outside Answers
	Memory  Memory
	Log     *slog.Logger
}

// Run measures until ctx ends.
func (m Meter) Run(ctx context.Context) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		m.Round(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Round measures once. A host that doesn't answer is left out; the watcher says so.
func (m Meter) Round(ctx context.Context, now time.Time) {
	points := map[rules.App]store.Point{}
	var mu sync.Mutex
	var all sync.WaitGroup
	for _, h := range m.Hosts {
		all.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			uses, err := h.Usage(ctx)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for name, u := range uses {
				points[rules.App{Host: h.ID(), Name: name}] = store.Point{At: now, First: u.Memory, Second: u.CPU}
			}
		})
	}
	all.Wait()
	for name, a := range m.Outside.Answers() {
		if a.Healthy {
			points[rules.App{Host: settings.Outside, Name: name}] = store.Point{At: now, First: float64(a.Took.Microseconds()) / 1000, Second: -1}
		}
	}
	if err := m.Memory.Measure(ctx, points); err != nil && ctx.Err() == nil {
		m.Log.Error("could not save the measurements", "err", err)
	}
}
