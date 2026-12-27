package measure

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/store"
	"chowkidar/internal/watch"
)

type host struct {
	id  string
	mem float64
	err error
}

func (h *host) ID() string { return h.id }
func (h *host) Usage(context.Context) (map[string]watch.Usage, error) {
	h.mem += 10
	return map[string]watch.Usage{"plex": {Memory: h.mem, CPU: h.mem - 20}}, h.err
}

type outside map[string]probe.Answer

func (o outside) Answers() map[string]probe.Answer { return o }

func TestRoundsBecomeAChart(t *testing.T) {
	file, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	m := Meter{
		Hosts:   []Host{&host{id: "local"}, &host{id: "gone", err: errors.New("offline")}},
		Memory:  file,
		Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Outside: outside{"shop": {Healthy: true, Took: 1500 * time.Microsecond}, "down": {Took: time.Second}},
	}
	now := time.Now()
	for i := range 4 {
		m.Round(t.Context(), now.Add(time.Duration(i-4)*time.Hour))
	}
	points := func(h, a string, n int) []store.Point {
		out, err := file.Points(t.Context(), rules.App{Host: h, Name: a}, now.Add(-4*time.Hour), now, n)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// memory 10, 20, 30, 40; processor unknown, 0, 10, 20
	if p := points("local", "plex", 2); len(p) != 2 || p[0].First != 15 || p[0].Second != 0 || p[1].First != 35 || p[1].Second != 15 {
		t.Errorf("%+v", p)
	}
	if p := points("outside", "shop", 1); len(p) != 1 || p[0].First != 1.5 || p[0].Second != -1 {
		t.Errorf("%+v", p)
	}
	if len(points("outside", "down", 1)) != 0 || len(points("gone", "plex", 1)) != 0 {
		t.Error("nothing to measure means no point")
	}
}
