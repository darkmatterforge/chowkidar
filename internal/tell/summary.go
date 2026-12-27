package tell

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/send"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

// SummaryDue says whether today's summary should go out, and counts it as sent.
func (d *Planner) SummaryDue(s settings.Settings, now time.Time) bool {
	today := now.In(zone(s)).Format(time.DateOnly)
	if !s.Messages.Summary || d.Summary == today || now.In(zone(s)).Format("15:04") < s.Messages.SummaryAt {
		return false
	}
	first := d.Summary == ""
	d.Summary = today
	return !first // on the first day there is nothing to sum up yet
}

// Announce queues a message that stands alone for the given agents, or for all.
func (d *Planner) Announce(m send.Message, to []string, s settings.Settings) {
	for _, a := range s.Agents {
		if !a.Off && (len(to) == 0 || slices.Contains(to, a.ID)) {
			d.Notices = append(d.Notices, &Notice{Agent: a.ID, Message: m})
		}
	}
}

// Recap sums up a day from its decisions and uptime.
func (d *Planner) Recap(made []store.Entry, spans []store.Span, from, to time.Time, more []string, s settings.Settings) send.Message {
	broke, fixed := map[string]int{}, 0
	for _, e := range made {
		switch {
		case e.App.Name == "" || e.At.Before(from):
		case e.Kind == rules.SawFailing:
			broke[e.App.Name]++
		case e.Kind == rules.Recovered:
			fixed++
		}
	}
	var up, all time.Duration
	for _, sp := range spans {
		since, until := sp.Since, sp.Until
		if since.Before(from) {
			since = from
		}
		if until.After(to) {
			until = to
		}
		if sp.App.Name == "" || sp.Mood == rules.Unmeasured || !until.After(since) {
			continue
		}
		all += until.Sub(since)
		if sp.Mood == rules.Up {
			up += until.Sub(since)
		}
	}
	m := send.Message{Title: "Daily summary: no problems", Link: s.Server.WebAddress, Tone: send.Good}
	var lines []string
	if len(broke) > 0 {
		total := 0
		names := make([]string, 0, len(broke))
		for n, c := range broke {
			total += c
			names = append(names, n)
		}
		slices.SortFunc(names, func(a, b string) int { return broke[b]*1000 - broke[a]*1000 + strings.Compare(a, b) })
		m.Title = fmt.Sprintf("Daily summary: %s, %d resolved", count(total, "problem"), fixed)
		for _, n := range names[:min(len(names), 5)] {
			lines = append(lines, n+": "+count(broke[n], "problem"))
		}
	}
	for _, p := range d.Problems {
		if p.Phase == Needs {
			t, _ := one(p, s)
			lines, m.Tone = append(lines, "Open: "+t), send.Bad
		}
	}
	if all > 0 {
		lines = append(lines, fmt.Sprintf("%.2f%% uptime over the last 24 hours", 100*float64(up)/float64(all)))
	}
	m.Text = strings.Join(append(lines, more...), "\n")
	return m
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
