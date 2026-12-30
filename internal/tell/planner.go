// Package tell decides who hears what, and when: one message per problem that changes
// as things happen, quiet nights, one message when many things fail together, and a
// daily summary. The Planner only plans; Runner sends and saves.
package tell

import (
	"fmt"
	"slices"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/send"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

// Phase is where a problem has got to.
type Phase string

const (
	Trying Phase = "trying" // Chowkidar is working on it
	Needs  Phase = "needs"  // it needs a person
	Fixed  Phase = "fixed"
	Halted Phase = "halted" // someone stopped or paused the app
)

// Problem is one app in trouble, or one host that can't be reached.
type Problem struct {
	App    rules.App // no name: the host itself
	Check  string    // the ID of its check
	Agents []string  // who may hear about it
	Phase  Phase
	Why    string
	Tries  int
	Since  time.Time
	Ended  time.Time
	Speak  time.Time // the earliest moment to say anything about this phase
}

func (p Problem) over() bool { return p.Phase == Fixed || p.Phase == Halted }

// Thread is one message an agent has, or is about to get, about one or more problems.
type Thread struct {
	Agent    string
	Problems []string
	Urgent   bool // it asked for help
	Dropped  bool // over a limit, so never sent
	Closed   bool // its last word has been sent
	Ref      string
	Shown    string // the text that was last sent
	Sent     time.Time
	Tries    int // of sending what is due now
	Next     time.Time
}

// Agent is what must be remembered about one agent.
type Agent struct {
	Sent        []time.Time // in the last day
	PausedUntil time.Time   // at a limit
	Why         string
	Trouble     string // the last thing that went wrong with sending
}

// Planner is everything remembered. It is saved as one document.
type Planner struct {
	Problems map[string]*Problem
	Threads  []*Thread
	Agents   map[string]*Agent
	Summary  string // the day the last summary went out
	Notices  []*Notice
}

// Notice is a message that stands alone: the summary, a start, or an update.
type Notice struct {
	Agent   string
	Message send.Message
	Tries   int
	Next    time.Time
}

const (
	gather  = 10 * time.Second // time for problems that belong together to arrive
	giveUp  = 12               // sending tries
	enough  = 3                // failed fixes before a check without a limit asks for help
	keepFor = 24 * time.Hour
)

// NewPlanner returns an empty planner.
func NewPlanner() *Planner {
	return &Planner{Problems: map[string]*Problem{}, Agents: map[string]*Agent{}}
}

func key(a rules.App) string { return a.Host + "/" + a.Name }

// Hear takes in one decision.
func (d *Planner) Hear(e store.Entry, checkID string, s settings.Settings) {
	k := key(e.App)
	p := d.Problems[k]
	if p != nil && p.over() && (e.Kind == rules.SawFailing || e.Kind == rules.GaveUp || e.Kind == rules.LostSight) {
		d.leave(k) // a new problem gets its own message
		p = nil
	}
	start := func(phase Phase, wait settings.Span) {
		if p == nil {
			p = &Problem{App: e.App, Check: checkID, Since: e.At, Agents: listeners(e.App, checkID, s)}
			d.Problems[k] = p
		}
		p.Phase, p.Why, p.Speak = phase, e.Why, e.At.Add(time.Duration(wait))
	}
	host := e.App.Name == ""
	switch {
	case e.Kind == rules.SawFailing:
		start(Trying, s.Messages.WaitFirst)
	case e.Kind == rules.GaveUp:
		start(Needs, 0)
	case host && e.Kind == rules.LostSight:
		start(Needs, offlineAfter(e.App.Host, s))
	case p == nil:
	case e.Kind == rules.Recovered || host && e.Kind == rules.SeenAgain:
		p.Phase, p.Ended = Fixed, e.At
	case e.Kind == rules.SawStopped || e.Kind == rules.Held:
		p.Phase, p.Why, p.Ended = Halted, e.Why, e.At
	case e.Kind == rules.Fix && e.Try > enough && endless(checkID, s):
		if p.Phase != Needs {
			start(Needs, 0)
			p.Why = fmt.Sprintf("%s, still failing after %d attempts", e.Why, enough)
		}
	case e.Kind == rules.Fix:
		p.Phase = Trying
	}
	if p != nil && e.Try > 0 {
		p.Tries = e.Try
	}
}

// leave parks a finished problem under a name of its own, so its message can still
// be brought up to date while a new problem of the same app begins.
func (d *Planner) leave(k string) {
	p := d.Problems[k]
	old := k + "@" + p.Since.Format(time.RFC3339Nano)
	d.Problems[old] = p
	delete(d.Problems, k)
	for _, t := range d.Threads {
		if i := slices.Index(t.Problems, k); i >= 0 {
			t.Problems[i] = old
		}
	}
}

// endless says whether a check goes on fixing for ever. It never gives up, so it must
// ask for help while it is still trying.
func endless(checkID string, s settings.Settings) bool {
	i := slices.IndexFunc(s.Checks, func(c settings.Check) bool { return c.ID == checkID })
	return i >= 0 && s.Checks[i].MaxTries == 0 && s.Checks[i].GiveUpAfter == 0
}

func offlineAfter(host string, s settings.Settings) settings.Span {
	for _, h := range s.Hosts {
		if h.ID == host {
			return h.OfflineAfter
		}
	}
	return 0
}

// listeners are the agents a problem may go to.
func listeners(a rules.App, checkID string, s settings.Settings) (out []string) {
	add := func(ids ...string) {
		for _, id := range ids {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	if a.Name == "" {
		for _, h := range s.Hosts {
			if h.ID == a.Host {
				add(h.Tell...)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	for _, g := range s.Agents {
		if g.EveryCheck {
			add(g.ID)
		}
	}
	for _, c := range s.Checks {
		if c.ID == checkID || a.Name == "" && (len(c.Hosts) == 0 || slices.Contains(c.Hosts, a.Host)) {
			add(c.Tell...)
		}
	}
	return out
}
