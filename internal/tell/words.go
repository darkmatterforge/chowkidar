package tell

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"
	"text/template"
	"time"

	"chowkidar/internal/press"
	"chowkidar/internal/send"
	"chowkidar/internal/settings"
)

func fingerprint(m send.Message) string { return m.Title + "\n" + m.Text }

// write puts a thread into words, as things stand now.
func (d *Planner) write(a settings.Agent, t *Thread, s settings.Settings, now time.Time) send.Message {
	var list []*Problem
	for _, k := range t.Problems {
		if p := d.Problems[k]; p != nil {
			list = append(list, p)
		}
	}
	m := send.Message{Tone: send.Good, Link: s.Server.WebAddress}
	if len(list) == 1 {
		p := list[0]
		m.Title, m.Text = one(p, s)
		own(&m, a, p, s)
		if m.Link != "" && p.App.Name != "" {
			m.Link = strings.TrimRight(m.Link, "/") + "/apps/" + url.PathEscape(p.App.Host) + "/" + url.PathEscape(p.App.Name)
		}
		if p.Phase == Needs && p.App.Name != "" && p.App.Host != settings.Outside {
			m.Press = press.Key(p.App)
			if m.Link != "" {
				m.Restart = m.Link + "?do=restart" // the page asks first
			}
		}
	} else {
		m.Title, m.Text = many(list, s)
	}
	for _, p := range list {
		if !p.over() {
			m.Tone = send.Bad
		}
	}
	if s.Server.Name != "" {
		m.Text = strings.TrimSpace(m.Text + "\nFrom " + s.Server.Name + ".")
	}
	return m
}

// one describes a single problem.
func one(p *Problem, s settings.Settings) (title, text string) {
	name, where := p.App.Name, ""
	if name == "" {
		return host(p, s)
	}
	if len(s.Hosts) > 1 {
		where = " On " + hostName(p.App.Host, s) + "."
	}
	switch p.Phase {
	case Trying:
		text = "Recovery in progress."
		if p.Tries > 0 {
			text = fmt.Sprintf("Recovery in progress, attempt %d.", p.Tries)
		}
		return name + " " + trouble(p.Why), text + where
	case Needs:
		return name + " needs attention", sentence(p.Why) + " Since " + clock(p.Since, s) + "." + where
	case Halted:
		return name + " is no longer monitored", sentence(p.Why) + where
	}
	return name + " recovered", fmt.Sprintf("Recovered after %s in %s.%s", tries(p.Tries), Long(p.Ended.Sub(p.Since)), where)
}

func host(p *Problem, s settings.Settings) (title, text string) {
	name := hostName(p.App.Host, s)
	title, text = name+" is unreachable", "Monitoring of its apps is suspended until it responds. Since "+clock(p.Since, s)+"."
	if p.over() {
		title, text = name+" is back online", "It was unreachable for "+Long(p.Ended.Sub(p.Since))+"."
	}
	for _, h := range s.Hosts {
		if h.ID == p.App.Host {
			text = cmp.Or(strings.ReplaceAll(map[bool]string{false: h.DownText, true: h.BackText}[p.over()], "{{.HostName}}", h.Name), text)
		}
	}
	return title, text
}

// many describes problems that came together.
func many(list []*Problem, s settings.Settings) (title, text string) {
	count := map[Phase]int{}
	var lines []string
	for _, p := range list {
		count[p.Phase]++
		t, _ := one(p, s)
		if p.Phase == Needs && p.App.Name != "" {
			t += ": " + p.Why
		}
		lines = append(lines, t)
	}
	of := func(n int) string {
		if n == len(list) {
			return fmt.Sprintf("%d apps", n)
		}
		return fmt.Sprintf("%d of %d apps", n, len(list))
	}
	switch open := count[Needs] + count[Trying]; {
	case count[Needs] > 0:
		title = of(count[Needs]) + " need attention"
	case open > 0:
		title = of(open) + " have problems"
	default:
		title = fmt.Sprintf("All %d apps recovered", len(list))
	}
	return title, strings.Join(lines, "\n")
}

// facts are what a person's own wording can use. The names are those of version 0.x.
type facts struct {
	ContainerName, Action, Reason, RuleName string
	BaseURL, ExternalHostname               string
	Cycle, MaxRetries, Cooldown             int
}

// own replaces the words with the agent's own, for the kinds that have some.
func own(m *send.Message, a settings.Agent, p *Problem, s settings.Settings) {
	kinds := map[Phase][]string{Trying: {"unhealthyDetected"}, Needs: {"retryLimit", "actionFailed"}, Fixed: {"containerRecovered"}}[p.Phase]
	if p.Phase == Trying && p.Tries > 0 {
		kinds = []string{"retrying", "unhealthyDetected"}
	}
	for _, k := range kinds {
		if w, ok := a.Wording[k]; ok {
			f := facts{
				ContainerName:    p.App.Name,
				Reason:           p.Why,
				Cycle:            p.Tries,
				BaseURL:          s.Server.WebAddress,
				ExternalHostname: s.Server.Name,
			}
			for _, c := range s.Checks {
				if c.ID == p.Check {
					f.RuleName, f.Action, f.MaxRetries, f.Cooldown = c.Name, c.Action, c.MaxTries, int(time.Duration(c.Wait).Seconds())
				}
			}
			m.Title, m.Text = cmp.Or(fill(w.Title, f), m.Title), cmp.Or(fill(w.Text, f), m.Text)
			return
		}
	}
}

// fill puts facts into someone's own wording. Wording that can't be read is sent as it is.
func fill(text string, f facts) string {
	t, err := template.New("").Parse(text)
	if err != nil {
		return text
	}
	var b strings.Builder
	if t.Execute(&b, f) != nil {
		return text
	}
	return b.String()
}

func hostName(id string, s settings.Settings) string {
	for _, h := range s.Hosts {
		if h.ID == id {
			return h.Name
		}
	}
	return id
}

// trouble turns a reason into the end of a sentence that starts with the app's name.
func trouble(why string) string {
	switch {
	case strings.HasPrefix(why, "crashed"), strings.HasPrefix(why, "ran "):
		return why
	case why == "stopped":
		return "stopped"
	case why == "unhealthy", why == "starting":
		return "is " + why
	}
	return "has a problem: " + why
}

func sentence(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + strings.TrimRight(s[1:], ".") + "."
}

func clock(t time.Time, s settings.Settings) string { return t.In(zone(s)).Format("15:04") }

func tries(n int) string {
	switch n {
	case 0:
		return "no action"
	case 1:
		return "1 attempt"
	}
	return fmt.Sprintf("%d attempts", n)
}

// Long says how long something took, in the one unit that fits.
func Long(d time.Duration) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch d = d.Round(time.Second); {
	case d < time.Minute:
		return plural(int(d.Seconds()), "second")
	case d < 2*time.Hour:
		return plural(int(d.Round(time.Minute).Minutes()), "minute")
	case d < 48*time.Hour:
		return plural(int(d.Round(time.Hour).Hours()), "hour")
	}
	return plural(int(d.Hours()/24), "day")
}
