package probe

import (
	"context"
	"net/http"
	"sync"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

// Check is one target and how often to look at it.
type Check struct {
	Name    string
	Every   time.Duration
	Timeout time.Duration
	Target  Target
	BeatKey string // where a heartbeat's last signal is kept
}

// Beat is the last signal of a heartbeat.
type Beat struct {
	At time.Time
	OK bool
}

// BeatKey names the saved signal of a check.
func BeatKey(checkID string) string { return "beat " + checkID }

// Beats reads saved signals.
type Beats interface {
	State(ctx context.Context, key string, out any) (bool, error)
}

// Outside makes everything that isn't in Docker look like one more host, so the same
// rules, history and messages apply to it.
type Outside struct {
	id     string
	checks func() []Check // as the settings are now
	web    *http.Client
	beats  Beats

	mu   sync.Mutex
	runs map[string]*run
}

type run struct {
	busy   bool
	next   time.Time
	answer Answer
	at     time.Time // when it answered
	given  bool      // the watcher has had it
}

// NewOutside returns the host of all checks outside Docker.
func NewOutside(id string, checks func() []Check, web *http.Client, beats Beats) *Outside {
	return &Outside{id: id, checks: checks, web: web, beats: beats, runs: map[string]*run{}}
}

// ID returns the host's ID.
func (o *Outside) ID() string { return o.id }

// Pace is how often to see which checks are due.
func (o *Outside) Pace() (every, timeout time.Duration) { return time.Second, time.Second }

// Look starts the checks that are due and hands over the answers there are. It never
// waits, so one slow site can't hold up another.
func (o *Outside) Look(ctx context.Context) (map[string]watch.Seen, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	now, still := time.Now(), map[string]*run{}
	out := map[string]watch.Seen{}
	for _, c := range o.checks() {
		r := o.runs[c.Name]
		if r == nil {
			r = &run{}
		}
		still[c.Name] = r
		if !r.busy && !now.Before(r.next) {
			r.busy, r.next = true, now.Add(c.Every)
			go o.ask(context.WithoutCancel(ctx), c, r)
		}
		if r.at.IsZero() {
			continue
		}
		in := watch.Seen{Reading: rules.Reading{Result: rules.Bad, Why: r.answer.Why}, Age: watch.Fresh}
		if r.answer.Healthy {
			in.Result = rules.Good
		}
		if r.given {
			in.Age = watch.Judged
		}
		r.given = true
		out[c.Name] = in
	}
	o.runs = still
	return out, nil
}

func (o *Outside) ask(ctx context.Context, c Check, r *run) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	if c.Target.Kind == "heartbeat" && o.beats != nil {
		var b Beat
		if ok, err := o.beats.State(ctx, c.BeatKey, &b); ok && err == nil {
			c.Target.Last, c.Target.LastOK = b.At, b.OK
		}
	}
	a := Ask(ctx, c.Target, o.web)
	o.mu.Lock()
	defer o.mu.Unlock()
	r.busy, r.answer, r.at, r.given = false, a, time.Now(), false
}

// Answers returns the last answer of each check, for people to read.
func (o *Outside) Answers() map[string]Answer {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := map[string]Answer{}
	for n, r := range o.runs {
		if !r.at.IsZero() {
			out[n] = r.answer
		}
	}
	return out
}

// Again makes a check look at once, or all of them when no name is given.
func (o *Outside) Again(name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for n, r := range o.runs {
		if name == "" || n == name {
			r.next = time.Time{}
		}
	}
}
