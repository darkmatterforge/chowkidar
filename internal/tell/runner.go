package tell

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"chowkidar/internal/send"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

const (
	stateKey  = "messages"
	sendLimit = 20 * time.Second
	dayRows   = 5000 // plenty for one day's summary
)

// Runner sends what the planner plans, and saves the planner after every change so that no
// message is lost or sent twice over a restart.
type Runner struct {
	file     *store.Store
	settings func() settings.Settings
	web      *http.Client
	log      *slog.Logger
	More     func() []string // extra lines for the daily summary
	service  func(settings.Agent) (send.Service, error)

	mu      sync.Mutex
	planner *Planner
	wake    chan struct{}
}

// NewRunner reads back what was still to be said.
func NewRunner(ctx context.Context, file *store.Store, get func() settings.Settings, web *http.Client, log *slog.Logger) (*Runner, error) {
	r := &Runner{
		file:     file,
		settings: get,
		web:      web,
		log:      log,
		planner:  NewPlanner(),
		wake:     make(chan struct{}, 1),
		More:     func() []string { return nil },
	}
	r.service = func(a settings.Agent) (send.Service, error) { return send.New(a.Service, a.Details, r.web) }
	if _, err := file.State(ctx, stateKey, r.planner); err != nil {
		return nil, err
	}
	return r, nil
}

// Hear takes in a decision. It never waits for a message to go out.
func (r *Runner) Hear(e store.Entry, checkID string) {
	r.mu.Lock()
	r.planner.Hear(e, checkID, r.settings())
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Say queues a message that stands alone, for every agent.
func (r *Runner) Say(m send.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.planner.Announce(m, nil, r.settings())
}

// Started tells whoever asked for it that Chowkidar is up.
func (r *Runner) Started() {
	s := r.settings()
	if !s.Messages.SayStart {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.planner.Announce(
		send.Message{
			Title: "Chowkidar has started",
			Text:  fmt.Sprintf("Watching %s on %s.", count(len(s.Checks), "check"), count(len(s.Hosts), "host")),
			Link:  s.Server.WebAddress,
		},
		s.Messages.StartTell,
		s,
	)
}

// Test sends one message now and returns what went wrong, if anything did.
func (r *Runner) Test(ctx context.Context, a settings.Agent) error {
	svc, err := r.service(a)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	_, err = svc.Post(
		ctx,
		send.Message{
			Title: "Test from Chowkidar",
			Text:  "If you can read this, " + a.Name + " works.",
			Link:  r.settings().Server.WebAddress,
		},
	)
	return err
}

// Sent counts the messages each agent has sent in the last day.
func (r *Runner) Sent() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]int{}
	for id, a := range r.planner.Agents {
		out[id] = len(a.Sent)
	}
	return out
}

// Resume lets an agent send again after it was paused at a limit.
func (r *Runner) Resume(ctx context.Context, agent string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a := r.planner.Agents[agent]; a != nil {
		a.PausedUntil, a.Why, a.Trouble = time.Time{}, "", ""
		a.Sent = nil // or the same limit would pause it again at once
		r.save(ctx)
	}
}

// Trouble says what is wrong with each agent, for the bell and the settings page, and
// which of them are paused at a limit.
func (r *Runner) Trouble() (out map[string]string, held map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out, held = map[string]string{}, map[string]bool{}
	for id, a := range r.planner.Agents {
		held[id] = a.PausedUntil.After(time.Now())
		if a.Trouble != "" {
			out[id] = a.Trouble
		} else if held[id] {
			out[id] = "Paused until " + clock(a.PausedUntil, r.settings()) + ": " + a.Why
		}
	}
	return out, held
}

// Run sends messages until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		r.round(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-r.wake:
		}
	}
}

// round sends everything that is due, one agent beside the other.
func (r *Runner) round(ctx context.Context, now time.Time) {
	s := r.settings()
	r.mu.Lock()
	r.summary(ctx, s, now)
	jobs := r.planner.Due(s, now)
	r.save(ctx)
	r.mu.Unlock()

	byAgent := map[string][]Job{}
	for _, j := range jobs {
		byAgent[j.Agent.ID] = append(byAgent[j.Agent.ID], j)
	}
	var all sync.WaitGroup
	for _, mine := range byAgent {
		all.Go(func() {
			for _, j := range mine {
				r.send(ctx, j, s)
			}
		})
	}
	all.Wait()
}

func (r *Runner) send(ctx context.Context, j Job, s settings.Settings) {
	ref, err := r.deliver(ctx, j)
	if ctx.Err() != nil {
		return // stopping: it is still due after the restart
	}
	if err != nil {
		r.log.Warn("MESSAGE NOT SENT", "agent", j.Agent.Name, "message", j.Message.Title, "why", err)
	} else {
		r.log.Info("MESSAGE", "agent", j.Agent.Name, "message", j.Message.Title, "changed", j.Edit != "")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.planner.Done(j, ref, err, s, time.Now())
	r.save(ctx)
}

func (r *Runner) deliver(ctx context.Context, j Job) (string, error) {
	svc, err := r.service(j.Agent)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, sendLimit)
	defer cancel()
	if j.Edit != "" {
		return "", svc.Edit(ctx, j.Edit, j.Message)
	}
	return svc.Post(ctx, j.Message)
}

func (r *Runner) summary(ctx context.Context, s settings.Settings, now time.Time) {
	if !r.planner.SummaryDue(s, now) {
		return
	}
	from := now.Add(-24 * time.Hour)
	made, err := r.file.History(ctx, store.Page{Limit: dayRows})
	if err == nil {
		var spans []store.Span
		if spans, err = r.checked(ctx, from); err == nil {
			r.planner.Announce(r.planner.Recap(made, spans, from, now, r.More(), s), nil, s)
		}
	}
	if err != nil {
		r.log.Error("could not write the daily summary", "err", err)
	}
}

// checked is the uptime of the apps a check covers. The others are measured too, but only
// for the dashboard.
func (r *Runner) checked(ctx context.Context, from time.Time) ([]store.Span, error) {
	spans, err := r.file.Spans(ctx, from)
	if err != nil {
		return nil, err
	}
	known, err := r.file.Records(ctx)
	return slices.DeleteFunc(spans, func(sp store.Span) bool { _, ok := known[sp.App]; return !ok }), err
}

func (r *Runner) save(ctx context.Context) {
	if err := r.file.SaveState(context.WithoutCancel(ctx), stateKey, r.planner); err != nil {
		r.log.Error("could not save the messages", "err", err)
	}
}
