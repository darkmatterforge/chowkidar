package rules

import (
	"errors"
	"testing"
	"time"
)

// sim runs an app through time, one check a minute, and counts what was decided.
type sim struct {
	t   *testing.T
	r   Record
	p   Policy
	now time.Time
	got map[Kind]int
	err error // what the next actions return
}

func newSim(t *testing.T) *sim {
	return &sim{t: t, r: Record{State: Healthy}, p: Defaults(), now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), got: map[Kind]int{}}
}

func (s *sim) note(ev []Event) {
	for _, e := range ev {
		s.got[e.Kind]++
		if e.Kind == Fix {
			var more []Event
			s.r, more = Done(s.r, "", s.err, s.p, s.now)
			s.note(more)
		}
	}
}

func (s *sim) see(n int, res Result, held string) {
	for range n {
		var ev []Event
		s.r, ev = Step(s.r, Reading{Result: res, Why: string(res)}, held, s.p, s.now)
		s.note(ev)
		s.now = s.now.Add(time.Minute)
	}
}

func (s *sim) want(state State, fixes, gaveUp, recovered int) {
	s.t.Helper()
	if s.r.State != state || s.got[Fix] != fixes || s.got[GaveUp] != gaveUp || s.got[Recovered] != recovered {
		s.t.Errorf(
			"state=%s fixes=%d gaveUp=%d recovered=%d, want %s %d %d %d (%+v)",
			s.r.State,
			s.got[Fix],
			s.got[GaveUp],
			s.got[Recovered],
			state,
			fixes,
			gaveUp,
			recovered,
			s.r,
		)
	}
}

func TestOneRestartFixesIt(t *testing.T) {
	s := newSim(t)
	s.see(2, Bad, "")
	s.want(Failing, 0, 0, 0)
	s.see(1, Bad, "")
	s.want(Settling, 1, 0, 0)
	s.see(2, Good, "")
	s.want(Settling, 1, 0, 0)
	s.see(1, Good, "")
	s.want(Healthy, 1, 0, 1)
}

func TestGivesUpOnceAndKeepsWatching(t *testing.T) {
	s := newSim(t)
	s.see(60, Bad, "")
	s.want(NeedsYou, 3, 1, 0)
	s.see(3, Good, "")
	s.want(Healthy, 3, 1, 1)
}

func TestBreakingAgainKeepsCounting(t *testing.T) {
	s := newSim(t)
	for range 6 {
		s.see(3, Bad, "")
		s.see(5, Good, "")
	}
	if s.got[Fix] != 3 || s.got[GaveUp] == 0 {
		t.Errorf("fixes=%d gaveUp=%d, want 3 fixes and then giving up", s.got[Fix], s.got[GaveUp])
	}
}

func TestTriesAreForgottenAfterTheHealthyTime(t *testing.T) {
	s := newSim(t)
	s.see(3, Bad, "")
	s.see(3, Good, "")
	s.see(29, Good, "")
	if s.r.Tries != 1 {
		t.Fatalf("forgotten too early: %+v", s.r)
	}
	s.see(2, Good, "")
	if s.r.Tries != 0 {
		t.Errorf("not forgotten after 30 healthy minutes: %+v", s.r)
	}
}

func TestWaitFollowsAFailedActionToo(t *testing.T) {
	s := newSim(t)
	s.p.Wait, s.err = 10*time.Minute, errors.New("timeout")
	s.see(10, Bad, "")
	s.want(Settling, 1, 0, 0)
	s.see(4, Bad, "")
	s.want(Settling, 2, 0, 0)
}

func TestDockersOwnRestartsAreLeftAlone(t *testing.T) {
	s := newSim(t)
	s.see(5, Restarting, "")
	s.want(Healthy, 0, 0, 0)
	s.see(30, Restarting, "")
	s.want(NeedsYou, 0, 1, 0)

	after := newSim(t)
	after.see(3, Bad, "")
	after.see(30, Restarting, "")
	after.want(NeedsYou, 1, 1, 0)
}

func TestStartingIsNotFailing(t *testing.T) {
	s := newSim(t)
	s.see(20, Starting, "")
	s.want(Healthy, 0, 0, 0)
	s.see(3, Bad, "")
	s.see(1, Starting, "")
	s.want(Settling, 2, 0, 0) // had its wait, still not up: a failed try

	slow := newSim(t)
	slow.see(3, Bad, "")
	slow.r, _ = Step(slow.r, Reading{Result: Starting, Grace: 10 * time.Minute}, "", slow.p, slow.now)
	slow.see(8, Starting, "")
	slow.want(Settling, 1, 0, 0) // the image asked for longer
}

func TestPauseKeepsTheCountAndNeverRecovers(t *testing.T) {
	s := newSim(t)
	s.see(3, Bad, "")
	s.see(30, Bad, "paused manually")
	s.want(Paused, 1, 0, 0)
	s.see(30, Good, "paused manually")
	s.want(Paused, 1, 0, 0)
	s.see(3, Bad, "")
	s.want(Settling, 2, 0, 0)
	if s.got[SawFailing] != 1 || s.got[Released] != 1 {
		t.Errorf("one problem should be announced once: %v", s.got)
	}
}

func TestOfflineHostJudgesNothing(t *testing.T) {
	s := newSim(t)
	s.see(3, Bad, "")
	s.see(60, CantTell, "")
	s.want(Unknown, 1, 0, 0)
	s.see(3, Good, "")
	s.want(Healthy, 1, 0, 1)
	if s.r.Tries != 1 {
		t.Errorf("time out of sight must not count as healthy: %+v", s.r)
	}
}

func TestCleanStop(t *testing.T) {
	s := newSim(t)
	s.see(10, StoppedClean, "")
	s.want(Stopped, 0, 0, 0)

	s = newSim(t)
	s.p.StartStopped = true
	s.see(3, StoppedClean, "")
	s.see(3, Good, "")
	s.see(3, Bad, "")
	s.want(Settling, 2, 0, 1) // still looked after once it was started
}

func TestOnlyTell(t *testing.T) {
	s := newSim(t)
	s.p.Action = ""
	s.see(20, Bad, "")
	s.want(NeedsYou, 0, 1, 0)
}

func TestGiveUpAfterATime(t *testing.T) {
	s := newSim(t)
	s.p.MaxTries, s.p.GiveUpAfter = 0, 10*time.Minute
	s.see(60, Bad, "")
	s.want(NeedsYou, 10, 1, 0)
}

func TestPress(t *testing.T) {
	s := newSim(t)
	s.see(60, Bad, "")
	r, ev, err := Press(s.r, "restart", "admin", s.now)
	if err != nil || r.Tries != 0 || r.State != Fixing || len(ev) != 1 {
		t.Fatalf("press: %+v %v %v", r, ev, err)
	}
	if _, _, err = Press(r, "stop", "admin", s.now); !errors.Is(err, ErrBusy) {
		t.Errorf("two actions at once: %v", err)
	}
	if r, ev := Step(r, Reading{Result: Bad}, "", s.p, s.now); r.State != Fixing || ev != nil {
		t.Errorf("a check acted beside a running action: %+v %v", r, ev)
	}
}

func TestWakeAfterARestart(t *testing.T) {
	now := time.Now()
	if r := Wake(Record{State: Fixing, Tries: 2}, Defaults(), now); r.State != Settling || r.Tries != 2 || !r.WaitUntil.After(now) {
		t.Errorf("%+v", r)
	}
	if r := Wake(Record{State: Paused, Tries: 1}, Defaults(), now); r.State != Paused {
		t.Errorf("a pause must survive: %+v", r)
	}
}

func TestResumeGivesFreshTries(t *testing.T) {
	now := time.Now()
	r, ev := Resume(Record{State: NeedsYou, Tries: 3, FailingSince: now.Add(-time.Hour)}, "ashish", now)
	if r.State != Failing || r.Tries != 0 || !r.FailingSince.Equal(now) || len(ev) != 1 || ev[0].Kind != Released {
		t.Errorf("%+v %+v", r, ev)
	}
	if r, ev := Resume(Record{State: Healthy, Tries: 1}, "ashish", now); r.Tries != 1 || ev != nil {
		t.Error("only an app that was given up on")
	}
}

// A window every night must not tell every morning what was known the evening before.
func TestAPauseDoesNotRepeatWhatWasSaid(t *testing.T) {
	s := newSim(t)
	s.see(2, StoppedClean, "")
	for range 3 {
		s.see(5, StoppedClean, "backup")
		s.see(5, StoppedClean, "")
	}
	if s.got[SawStopped] != 1 || s.r.State != Stopped {
		t.Errorf("stopped was said %d times, and it is %s", s.got[SawStopped], s.r.State)
	}
	s.see(2, Good, "backup")
	s.see(3, Good, "")
	s.want(Healthy, 0, 0, 0)

	s = newSim(t)
	s.see(60, Bad, "")
	for range 3 {
		s.see(5, Bad, "backup")
		s.see(5, CantTell, "")
		s.see(60, Bad, "")
	}
	s.want(NeedsYou, 3, 1, 0)
	s.see(3, Good, "")
	s.want(Healthy, 3, 1, 1)
}
