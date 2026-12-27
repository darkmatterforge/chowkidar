package tell

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"time"

	"chowkidar/internal/send"
	"chowkidar/internal/settings"
)

// Job is one thing to send now. After sending it, call Done with what came of it.
type Job struct {
	Agent   settings.Agent
	Message send.Message
	Edit    string // the message to change, or empty to send a new one
	thread  *Thread
	notice  *Notice
	text    string
	forced  bool // counts for no limit
	last    bool // nothing more will follow
}

// Due says what must be sent now.
func (d *Planner) Due(s settings.Settings, now time.Time) (jobs []Job) {
	d.tidy(now)
	for _, a := range s.Agents {
		if a.Off || a.PausedUntil != nil && now.Before(*a.PausedUntil) {
			continue
		}
		jobs = append(jobs, d.dueFor(a, s, now)...)
	}
	return jobs
}

func (d *Planner) dueFor(a settings.Agent, s settings.Settings, now time.Time) (jobs []Job) {
	quiet := quietAt(s, now)
	if a.Level != settings.SummaryOnly {
		d.open(a, s, now, quiet)
		for _, t := range d.Threads {
			if t.Agent == a.ID && !now.Before(t.Next) {
				if j, ok := d.thread(a, t, s, now, quiet); ok {
					jobs = append(jobs, j)
				}
			}
		}
	}
	for _, n := range d.Notices {
		if n.Agent == a.ID && !now.Before(n.Next) && !quiet {
			jobs = append(jobs, Job{Agent: a, Message: n.Message, notice: n})
		}
	}
	return slices.DeleteFunc(jobs, func(j Job) bool { return !d.allowed(j, s, now) })
}

// open starts threads for problems this agent should hear about and hasn't yet.
func (d *Planner) open(a settings.Agent, s settings.Settings, now time.Time, quiet bool) {
	level := cmp.Or(a.Level, s.Messages.Level)
	var urgent, trying []string
	ask, say := false, false // whether one of them has waited long enough for all
	for _, k := range slices.Sorted(maps.Keys(d.Problems)) {
		p := d.Problems[k]
		if !slices.Contains(p.Agents, a.ID) || p.over() {
			continue
		}
		has, asked := d.threadsOf(a.ID, k)
		switch {
		case p.Phase == Needs && !asked && !now.Before(p.Speak):
			urgent, ask = append(urgent, k), ask || !now.Before(p.Speak.Add(gather))
		case p.Phase == Trying && !has && level != settings.OnlyWhenNeeded && !quiet && !now.Before(p.Speak.Add(-gather)):
			trying, say = append(trying, k), say || !now.Before(p.Speak)
		}
	}
	if !ask {
		urgent = nil
	}
	if !say {
		trying = nil
	}
	for _, k := range urgent {
		d.takeOver(a.ID, k)
	}
	start := func(keys []string, urgent bool) {
		if s.Messages.Separate {
			for _, k := range keys {
				d.Threads = append(d.Threads, &Thread{Agent: a.ID, Problems: []string{k}, Urgent: urgent})
			}
		} else if len(keys) > 0 {
			d.Threads = append(d.Threads, &Thread{Agent: a.ID, Problems: keys, Urgent: urgent})
		}
	}
	start(urgent, true)
	start(trying, false)
}

// takeOver ends an earlier message about a problem that now needs a person. One that
// can still be changed stays, so it ends up telling the truth.
func (d *Planner) takeOver(agent, k string) {
	d.Threads = slices.DeleteFunc(d.Threads, func(t *Thread) bool {
		if t.Agent != agent || t.Ref != "" || !slices.Contains(t.Problems, k) {
			return false
		}
		t.Problems = slices.DeleteFunc(t.Problems, func(other string) bool { return other == k })
		return len(t.Problems) == 0
	})
}

func (d *Planner) threadsOf(agent, k string) (has, asked bool) {
	for _, t := range d.Threads {
		if t.Agent == agent && slices.Contains(t.Problems, k) {
			has, asked = true, asked || t.Urgent
		}
	}
	return has, asked
}

// thread says what one thread needs now: its first message, a change, or a reminder.
func (d *Planner) thread(a settings.Agent, t *Thread, s settings.Settings, now time.Time, quiet bool) (Job, bool) {
	m := d.write(a, t, s, now)
	over := d.over(t)
	j := Job{Agent: a, Message: m, thread: t, text: fingerprint(m), forced: t.Urgent, last: over}
	remind := t.Urgent && !over && !quiet && s.Messages.RemindEvery > 0 && !t.Sent.IsZero() &&
		now.Sub(t.Sent) >= time.Duration(s.Messages.RemindEvery)
	switch {
	case t.Dropped:
		return j, false
	case t.Sent.IsZero():
		return j, true
	case remind:
		j.Message.Title = "Still: " + j.Message.Title
		return j, true
	case j.text == t.Shown:
		return j, false
	case t.Ref != "":
		j.Edit, j.forced = t.Ref, true // nobody's phone rings for a change
		return j, true
	case over:
		return j, !quiet
	}
	// A service that can't change its messages: only "everything" wants each step, and
	// asking for help has a message of its own.
	asks := !t.Urgent && slices.ContainsFunc(t.Problems, func(k string) bool { p := d.Problems[k]; return p != nil && p.Phase == Needs })
	return j, cmp.Or(a.Level, s.Messages.Level) == settings.Everything && !quiet && !asks
}

func (d *Planner) over(t *Thread) bool {
	for _, k := range t.Problems {
		if p := d.Problems[k]; p != nil && !p.over() {
			return false
		}
	}
	return true
}

// allowed holds back what goes over an agent's limits. What needs a person always goes.
func (d *Planner) allowed(j Job, s settings.Settings, now time.Time) bool {
	if j.forced {
		return true
	}
	m := d.agent(j.Agent.ID)
	if now.Before(m.PausedUntil) {
		return false
	}
	m.PausedUntil, m.Why = time.Time{}, ""
	recent := func(d time.Duration) (n int) {
		for _, t := range m.Sent {
			if now.Sub(t) < d {
				n++
			}
		}
		return n
	}
	midnight := startOfDay(s, now).AddDate(0, 0, 1)
	var until time.Time
	switch window := time.Duration(j.Agent.BurstWindow); {
	case j.Agent.DailyLimit > 0 && recent(now.Sub(startOfDay(s, now))) >= j.Agent.DailyLimit:
		until = midnight
	case j.Agent.BurstLimit > 0 && recent(window) >= j.Agent.BurstLimit:
		until = now.Add(window)
	default:
		return true
	}
	if j.Agent.DropQuietly {
		d.drop(j)
		return false
	}
	m.PausedUntil, m.Why = until, "it reached its limit"
	return false
}

// drop gives up on a job for good.
func (d *Planner) drop(j Job) {
	if j.notice != nil {
		j.notice.Tries = giveUp
		return
	}
	j.thread.Dropped = true
}

// Done takes in what came of a job.
func (d *Planner) Done(j Job, ref string, err error, s settings.Settings, now time.Time) {
	m := d.agent(j.Agent.ID)
	if j.thread != nil && errors.Is(err, send.ErrNoEdit) {
		j.thread.Ref = "" // from now on, treat it as a message that can't change
		return
	}
	if err != nil {
		m.Trouble = err.Error()
		d.failed(j, err, m, s, now)
		return
	}
	m.Trouble = ""
	if j.Edit == "" {
		m.Sent = append(m.Sent, now)
	}
	if j.notice != nil {
		j.notice.Tries = giveUp // sent: tidy takes it away
		return
	}
	t := j.thread
	t.Shown, t.Tries, t.Next, t.Closed = j.text, 0, time.Time{}, j.last
	if j.Edit == "" {
		t.Ref, t.Sent = ref, now
	}
}

func (d *Planner) failed(j Job, err error, m *Agent, s settings.Settings, now time.Time) {
	var tries *int
	var next *time.Time
	if j.notice != nil {
		tries, next = &j.notice.Tries, &j.notice.Next
	} else {
		tries, next = &j.thread.Tries, &j.thread.Next
	}
	*tries++
	pause := min(5*time.Second<<*tries, 10*time.Minute)
	var busy send.BusyError
	if errors.As(err, &busy) {
		pause = max(pause, busy.After)
		if j.Agent.PauseOnFull && !j.forced {
			m.PausedUntil, m.Why = startOfDay(s, now).AddDate(0, 0, 1), "the service said it had too many messages"
		}
	}
	*next = now.Add(pause)
	if *tries >= giveUp && !j.forced {
		d.drop(j)
	}
}

func (d *Planner) agent(id string) *Agent {
	if d.Agents[id] == nil {
		d.Agents[id] = &Agent{}
	}
	return d.Agents[id]
}

// tidy forgets what nobody needs any more.
func (d *Planner) tidy(now time.Time) {
	d.Notices = slices.DeleteFunc(d.Notices, func(n *Notice) bool { return n.Tries >= giveUp })
	d.Threads = slices.DeleteFunc(d.Threads, func(t *Thread) bool {
		untold := t.Sent.IsZero() || t.Dropped // it ended before anyone heard of it
		return d.over(t) && (t.Closed || untold || now.Sub(d.ended(t)) > keepFor)
	})
	used := map[string]bool{}
	for _, t := range d.Threads {
		for _, k := range t.Problems {
			used[k] = true
		}
	}
	for k, p := range d.Problems {
		if p.over() && !used[k] {
			delete(d.Problems, k)
		}
	}
	for _, a := range d.Agents {
		a.Sent = slices.DeleteFunc(a.Sent, func(t time.Time) bool { return now.Sub(t) > keepFor })
	}
}

func (d *Planner) ended(t *Thread) (last time.Time) {
	for _, k := range t.Problems {
		if p := d.Problems[k]; p != nil && p.Ended.After(last) {
			last = p.Ended
		}
	}
	return last
}

func zone(s settings.Settings) *time.Location {
	if z, err := time.LoadLocation(s.Server.ScheduleZone); err == nil {
		return z
	}
	return time.UTC
}

func startOfDay(s settings.Settings, now time.Time) time.Time {
	y, m, day := now.In(zone(s)).Date()
	return time.Date(y, m, day, 0, 0, 0, 0, zone(s))
}

// quietAt says whether it is quiet time. A quiet time may run over midnight.
func quietAt(s settings.Settings, now time.Time) bool {
	if !s.Messages.Quiet {
		return false
	}
	at, from, to := now.In(zone(s)).Format("15:04"), s.Messages.QuietFrom, s.Messages.QuietTo
	if from <= to {
		return at >= from && at < to
	}
	return at >= from || at < to
}
