package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"chowkidar/internal/web"
)

const latestRelease = "https://api.github.com/repos/darkmatterforge/chowkidar/releases/latest"

// releases looks once a day whether there is a newer Chowkidar. It only tells; the
// updates of other apps don't touch Chowkidar itself.
type releases struct {
	client  *http.Client
	address string
	latest  atomic.Value
}

func (r *releases) run(ctx context.Context) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		r.ask(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ask keeps quiet when there is no answer: a server without internet is fine.
func (r *releases) ask(ctx context.Context) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.address, nil)
	if err != nil {
		return
	}
	res, err := r.client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = res.Body.Close() }()
	var got struct {
		Tag string    `json:"tag_name"`
		At  time.Time `json:"published_at"`
	}
	if res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&got) == nil {
		r.latest.Store(web.Release{Version: strings.TrimPrefix(got.Tag, "v"), At: got.At})
	}
}

// newer returns the latest release when it is newer than this one, or nil.
func (r *releases) newer() *web.Release {
	if latest, ok := r.latest.Load().(web.Release); ok && isNewer(latest.Version, version) {
		return &latest
	}
	return nil
}

func isNewer(latest, now string) bool {
	a, ok := numbers(latest)
	b, known := numbers(now)
	return ok && known && slices.Compare(a, b) > 0
}

// numbers reads 1.2.3. A build that isn't a release has none.
func numbers(v string) (out []int, ok bool) {
	for part := range strings.SplitSeq(strings.TrimPrefix(v, "v"), ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}
