// Package rules decides what happens to an app: when it counts as failing, when a
// fix may start, how long to wait after it, when it counts as fixed and when to
// give up. It touches no clock, network or disk: the caller passes the time and a
// reading, and gets back the new record and what to do, so every rule can be tested.
package rules

import (
	"errors"
	"time"
)

// State is the one thing an app is at any moment.
type State string

const (
	Healthy  State = "healthy"
	Failing  State = "failing"   // bad checks are being counted, or a fix is about to start
	Fixing   State = "fixing"    // an action is running
	Settling State = "settling"  // waiting after a try, then collecting good checks
	NeedsYou State = "needs-you" // gave up, or there is nothing to try
	Paused   State = "paused"
	Unknown  State = "unknown" // its host can't be reached
	Stopped  State = "stopped" // stopped cleanly, and its check leaves it that way
)

// Result is what one check saw.
type Result string

const (
	Good         Result = "good"
	Bad          Result = "bad"
	Starting     Result = "starting"   // running, and its first health check is not in yet
	Restarting   Result = "restarting" // its host is restarting it, as Docker's restart policy does
	StoppedClean Result = "stopped"
	CantTell     Result = "cant-tell"
)

// Reading is one look at an app.
type Reading struct {
	Result Result
	Why    string
	Grace  time.Duration // how long the image itself allows for starting
}

// Policy is what the app's check asks for.
type Policy struct {
	Action       string // empty: only tell
	BadChecks    int
	GoodChecks   int
	MaxTries     int           // 0: no limit
	GiveUpAfter  time.Duration // 0: no limit
	Wait         time.Duration
	ForgetAfter  time.Duration
	StuckAfter   time.Duration
	StartStopped bool
}

// Defaults are the values a new check starts with.
func Defaults() Policy {
	return Policy{
		Action: "restart", BadChecks: 3, GoodChecks: 3, MaxTries: 3,
		Wait: time.Minute, ForgetAfter: 30 * time.Minute, StuckAfter: 5 * time.Minute,
	}
}

// Record is everything remembered about an app. It is saved after every step, so
// tries, waits and pauses outlive a restart of Chowkidar.
type Record struct {
	State        State     `json:"state"`
	Why          string    `json:"why,omitempty"`
	Bad          int       `json:"bad,omitempty"`
	Good         int       `json:"good,omitempty"`
	Tries        int       `json:"tries,omitempty"`
	WaitUntil    time.Time `json:"waitUntil,omitzero"`
	FailingSince time.Time `json:"failingSince,omitzero"`
	HealthySince time.Time `json:"healthySince,omitzero"`
	StuckSince   time.Time `json:"stuckSince,omitzero"`
	// Before is where an app goes back to after a pause or a lost host, when nothing new is
	// to be said about it: it was stopped, or needed a person, already.
	Before State `json:"before,omitempty"`
}

// Mood is what the uptime bars show: up, down, or not measured.
type Mood int

const (
	Unmeasured Mood = iota
	Up
	Down
)

// Mood returns the mood of the app. Bad checks that are still being counted
// don't make it down yet.
func (r Record) Mood() Mood {
	switch {
	case r.State == Paused || r.State == Unknown || r.State == Stopped:
		return Unmeasured
	case r.FailingSince.IsZero():
		return Up
	}
	return Down
}

// Kind names a decision. Each one becomes a log line and a history entry.
type Kind string

const (
	SawFailing Kind = "failing"
	Fix        Kind = "fix" // the caller must run Action, then call Done
	Waiting    Kind = "waiting"
	Recovered  Kind = "recovered"
	GaveUp     Kind = "gave-up"
	Held       Kind = "paused"
	Released   Kind = "resumed"
	LostSight  Kind = "cant-tell"
	SeenAgain  Kind = "seen-again"
	SawStopped Kind = "stopped"
	Updated    Kind = "updated"
	WentBack   Kind = "went-back" // an update that was undone
)

// Event is one decision and the reason for it.
type Event struct {
	Kind   Kind
	Why    string
	Action string
	Try    int
	Until  time.Time
	Said   string // what a fix script printed
}

// ErrBusy means a fix is already running on the app.
var ErrBusy = errors.New("a fix is already running on this app")

// Step applies one reading. held is the reason the app is paused, or empty.
func Step(r Record, in Reading, held string, p Policy, now time.Time) (Record, []Event) {
	switch {
	case r.State == Fixing:
		return r, nil // Done moves it on
	case held != "":
		return pause(r, held)
	case in.Result == CantTell:
		return loseSight(r, in)
	}
	var ev []Event
	switch r.State {
	case Paused:
		r, ev = back(r), append(ev, Event{Kind: Released, Why: in.Why, Try: r.Tries})
	case Unknown:
		r, ev = back(r), append(ev, Event{Kind: SeenAgain, Why: in.Why, Try: r.Tries})
	}
	if in.Result != Restarting {
		r.StuckSince = time.Time{}
	}
	if now.Before(r.WaitUntil) {
		return r, ev // nothing counts for or against the app during its wait
	}
	r, more := read(r, in, p, now)
	return r, append(ev, more...)
}

func read(r Record, in Reading, p Policy, now time.Time) (Record, []Event) {
	switch in.Result {
	case Good:
		return good(r, p, now)
	case Restarting:
		return hostRestarting(r, in, p, now)
	case Starting:
		if r.State == Settling && in.Grace <= p.Wait {
			return bad(r, in, p, now) // it had its wait and is still not up
		}
		if r.State == Settling {
			r.WaitUntil = now.Add(in.Grace - p.Wait) // the image asks for longer
		}
		return r, nil
	case StoppedClean:
		if !p.StartStopped {
			return stopped(r, in)
		}
	}
	return bad(r, in, p, now)
}

func good(r Record, p Policy, now time.Time) (Record, []Event) {
	r.Bad = 0
	if r.State == Healthy {
		if r.HealthySince.IsZero() {
			r.HealthySince = now
		}
		if now.Sub(r.HealthySince) >= p.ForgetAfter {
			r.Tries = 0
		}
		return r, nil
	}
	ill := !r.FailingSince.IsZero()
	r.Good++
	if ill && r.Good < p.GoodChecks {
		return r, nil
	}
	tries := r.Tries
	r = Record{State: Healthy, Tries: tries, HealthySince: now}
	if !ill {
		return r, nil
	}
	return r, []Event{{Kind: Recovered, Why: "enough good checks in a row", Try: tries}}
}

func bad(r Record, in Reading, p Policy, now time.Time) (Record, []Event) {
	r.Good, r.Why, r.HealthySince = 0, in.Why, time.Time{}
	switch r.State {
	case NeedsYou:
		return r, nil // told once, still watching
	case Settling:
		return try(r, in, p, now) // the last try didn't work
	}
	r.State = Failing
	r.Bad++
	if r.Bad < p.BadChecks {
		return r, nil
	}
	var ev []Event
	if r.FailingSince.IsZero() {
		r.FailingSince = now
		ev = append(ev, Event{Kind: SawFailing, Why: in.Why, Try: r.Tries})
	}
	r, more := try(r, in, p, now)
	return r, append(ev, more...)
}

// try starts the next fix, or gives up when there is none left.
func try(r Record, in Reading, p Policy, now time.Time) (Record, []Event) {
	switch {
	case p.Action == "":
		return giveUp(r, in.Why+", and nothing is set to fix it")
	case p.MaxTries > 0 && r.Tries >= p.MaxTries:
		return giveUp(r, in.Why+", and every try was used")
	case p.GiveUpAfter > 0 && now.Sub(r.FailingSince) >= p.GiveUpAfter:
		return giveUp(r, in.Why+", and the time for fixing it ran out")
	}
	r.State = Fixing
	r.Tries++
	return r, []Event{{Kind: Fix, Why: in.Why, Action: p.Action, Try: r.Tries}}
}

func giveUp(r Record, why string) (Record, []Event) {
	r.State, r.Why = NeedsYou, why
	return r, []Event{{Kind: GaveUp, Why: why, Try: r.Tries}}
}

// hostRestarting never adds a restart on top of its host's own.
func hostRestarting(r Record, in Reading, p Policy, now time.Time) (Record, []Event) {
	r.Good, r.HealthySince = 0, time.Time{}
	if r.StuckSince.IsZero() {
		r.StuckSince = now
	}
	if r.State == NeedsYou || now.Sub(r.StuckSince) < p.StuckAfter {
		return r, nil
	}
	if r.FailingSince.IsZero() {
		r.FailingSince = r.StuckSince
	}
	return giveUp(r, "it keeps being restarted: "+in.Why)
}

func stopped(r Record, in Reading) (Record, []Event) {
	if r.State == Stopped {
		return r, nil
	}
	return Record{State: Stopped, Why: in.Why, Tries: r.Tries}, []Event{{Kind: SawStopped, Why: in.Why}}
}

func pause(r Record, why string) (Record, []Event) {
	if r.State == Paused {
		r.Why = why
		return r, nil
	}
	r = setAside(r, Paused, why)
	return r, []Event{{Kind: Held, Why: why, Try: r.Tries}}
}

func loseSight(r Record, in Reading) (Record, []Event) {
	if r.State == Unknown {
		return r, nil
	}
	r = setAside(r, Unknown, in.Why)
	return r, []Event{{Kind: LostSight, Why: in.Why, Try: r.Tries}}
}

// setAside stops judging an app for a while, and remembers what was already said about it.
func setAside(r Record, state State, why string) Record {
	if r.State == Stopped || r.State == NeedsYou {
		r.Before = r.State
	}
	r.State, r.Why, r.HealthySince, r.StuckSince = state, why, time.Time{}, time.Time{}
	return r
}

// back returns an app that was paused or out of sight to where it can be judged
// again: one that was in trouble must still earn its good checks.
func back(r Record) Record {
	before := r.Before
	r.Bad, r.Good, r.Why, r.Before = 0, 0, "", ""
	if before != "" {
		r.State = before
		return r
	}
	r.State = Failing
	if r.FailingSince.IsZero() {
		r.State = Healthy
	}
	return r
}

// Done records the end of an action. The wait follows whether it worked or not.
func Done(r Record, said string, err error, p Policy, now time.Time) (Record, []Event) {
	why := "the action finished"
	if err != nil {
		why = "the action failed: " + err.Error()
	}
	r.State, r.Why, r.Bad, r.Good, r.WaitUntil = Settling, why, 0, 0, now.Add(p.Wait)
	return r, []Event{{Kind: Waiting, Why: why, Try: r.Tries, Until: r.WaitUntil, Said: said}}
}

// Press starts an action someone asked for. It counts from zero again and never
// runs beside a fix that is already going.
func Press(r Record, action, who string, now time.Time) (Record, []Event, error) {
	if r.State == Fixing {
		return r, nil, ErrBusy
	}
	if r.FailingSince.IsZero() {
		r.FailingSince = now
	}
	r.State, r.Tries, r.Bad, r.Good, r.WaitUntil = Fixing, 0, 0, 0, time.Time{}
	return r, []Event{{Kind: Fix, Why: "asked for by " + who, Action: action}}, nil
}

// Resume gives an app that was given up on a fresh set of tries. Anything else stays
// as it is.
func Resume(r Record, who string, now time.Time) (Record, []Event) {
	if r.State != NeedsYou {
		return r, nil
	}
	r = Record{State: Failing, Why: r.Why, FailingSince: now}
	return r, []Event{{Kind: Released, Why: "asked for by " + who}}
}

// Wake prepares a record read back after Chowkidar itself restarted. An action
// that was running has an unknown end, so the app gets its wait and is judged again.
func Wake(r Record, p Policy, now time.Time) Record {
	if r.State == Fixing {
		r.State, r.WaitUntil = Settling, now.Add(p.Wait)
	}
	return r
}
