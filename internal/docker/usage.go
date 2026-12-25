package docker

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"chowkidar/internal/rules"
)

// Usage is what one running container uses.
type Usage struct {
	Memory float64 // percent of its limit
	CPU    float64 // percent of one core since the last look; negative when not known yet
}

const sideBySide = 8 // questions to Docker at a time

type spent struct {
	cpu uint64
	at  time.Time
}

// Usage reads what every running container uses. The processor figure is the average
// since the last call, so the first call has none.
func (h *Host) Usage(ctx context.Context) (map[string]Usage, error) {
	seen, err := h.Look(ctx)
	if err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var all sync.WaitGroup
	slots, out, now := make(chan struct{}, sideBySide), map[string]Usage{}, map[string]spent{}
	for name, in := range seen {
		all.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			s, err := h.stats(ctx, in.Facts.ID)
			if err != nil || s.MemoryStats.Limit == 0 {
				return // stopped, or gone since the look
			}
			mu.Lock()
			defer mu.Unlock()
			now[in.Facts.ID] = spent{s.CPUStats.CPUUsage.TotalUsage, s.Read}
			out[name] = Usage{Memory: share(s.MemoryStats), CPU: h.spent[in.Facts.ID].until(now[in.Facts.ID])}
		})
	}
	all.Wait()
	h.spent = now
	return out, ctx.Err()
}

// Memory says how much of its limit an app uses. One without a limit is measured against
// the whole machine, as Docker does.
func (h *Host) Memory(ctx context.Context, f rules.Facts) (percent float64, err error) {
	s, err := h.stats(ctx, f.ID)
	if err != nil {
		return 0, err
	}
	if s.MemoryStats.Limit == 0 {
		return 0, errors.New("it isn't running")
	}
	return share(s.MemoryStats), nil
}

func share(m container.MemoryStats) float64 { return 100 * float64(used(m)) / float64(m.Limit) }

func (h *Host) stats(ctx context.Context, id string) (s container.StatsResponse, err error) {
	res, err := h.api.ContainerStats(ctx, id, client.ContainerStatsOptions{})
	if err != nil {
		return s, err
	}
	defer func() { _ = res.Body.Close() }()
	return s, json.NewDecoder(res.Body).Decode(&s)
}

// used leaves out the file cache, as the docker command does.
func used(m container.MemoryStats) uint64 {
	for _, k := range []string{"inactive_file", "total_inactive_file"} {
		if cache := m.Stats[k]; cache > 0 && cache < m.Usage {
			return m.Usage - cache
		}
	}
	return m.Usage
}

func (was spent) until(is spent) float64 {
	if was.at.IsZero() || is.cpu < was.cpu || !is.at.After(was.at) {
		return -1
	}
	return 100 * float64(is.cpu-was.cpu) / float64(is.at.Sub(was.at))
}
