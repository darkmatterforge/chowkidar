package web

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	fewGuesses  = 5   // wrong passwords from one place before it has to wait
	mostGuesses = 100 // from everywhere together
	guessPause  = time.Minute
)

// guesses slows down whoever guesses passwords, without keeping others out.
type guesses struct {
	mu    sync.Mutex
	from  map[string]int // wrong ones in this minute, by where they came from
	all   int
	until time.Time // when the minute is over
}

// fresh starts a new minute when the last one is over. It is called with the lock held.
func (g *guesses) fresh(now time.Time) {
	if !now.Before(g.until) {
		g.from, g.all, g.until = map[string]int{}, 0, now.Add(guessPause)
	}
}

func (g *guesses) tooMany(from string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fresh(now)
	return g.from[from] >= fewGuesses || g.all >= mostGuesses
}

func (g *guesses) wrong(from string, now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fresh(now)
	g.from[from]++
	g.all++
}

func (g *guesses) right(from string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.from, from)
}

// caller is where a request came from. Behind a proxy on the same network that is what the
// proxy wrote down last; from anywhere else nobody's word is taken for it.
func caller(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	at, err := netip.ParseAddr(host)
	if err != nil || !at.IsPrivate() && !at.IsLoopback() {
		return host
	}
	list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if last, err := netip.ParseAddr(strings.TrimSpace(list[len(list)-1])); err == nil {
		return last.String()
	}
	return host
}
