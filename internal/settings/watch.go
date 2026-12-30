package settings

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/maintenance"
	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

// Watch turns the settings into what the watcher follows at this moment.
func (s Settings) Watch(now time.Time) watch.Setup {
	out := watch.Setup{HostNames: map[string]string{Outside: "Outside Docker"}, HandsOff: map[string]bool{}}
	for _, h := range s.Hosts {
		out.HostNames[h.ID], out.HandsOff[h.ID] = h.Name, h.HandsOff
	}
	for _, c := range s.Checks {
		out.Checks = append(out.Checks, watch.Check{
			Check: rules.Check{ID: c.ID, Name: c.Name, Off: c.Off, Paused: c.Paused, Match: c.fit},
			Policy: rules.Policy{
				Action: c.Action, BadChecks: c.BadChecks, GoodChecks: c.GoodChecks, MaxTries: c.MaxTries,
				GiveUpAfter: time.Duration(c.GiveUpAfter), Wait: time.Duration(c.Wait), ForgetAfter: time.Duration(c.ForgetAfter),
				StuckAfter: time.Duration(c.StuckAfter), StartStopped: c.StartStopped,
			},
			Every: time.Duration(
				c.Every,
			), Timeout: time.Duration(c.Timeout), HealthScript: c.HealthScript, MemoryBelow: c.MemoryBelow, Script: c.Script, FixApp: rules.App(c.FixApp),
		})
	}
	for _, a := range s.PausedApps {
		out.PausedApps = append(out.PausedApps, rules.App(a))
	}
	for _, w := range maintenance.Open(s.Windows, now) {
		out.Windows = append(
			out.Windows,
			rules.Window{
				Name:   w.Title,
				All:    w.Everything,
				Hosts:  w.DockerHostIDs,
				Checks: w.JobIDs,
				Stops:  w.OnStart == maintenance.CancelRunning,
			},
		)
	}
	return out
}

// Probes are the checks that look outside Docker, ready to be asked.
func (s Settings) Probes() (out []probe.Check) {
	zone, err := time.LoadLocation(s.Server.ScheduleZone)
	if err != nil {
		zone = time.UTC
	}
	for _, c := range s.Checks {
		if c.Kind == "" || c.Off {
			continue
		}
		t := c.Target
		p := probe.Target{
			Kind: c.Kind, Address: t.Address, Port: t.Port, Method: t.Method, TLS: t.TLS, SkipVerify: t.SkipVerify, Database: t.Database,
			Query: t.Query, Record: t.Record, Server: t.Server, Script: t.Script, Expect: t.Expect, Zone: zone,
		}
		for _, l := range s.Logins {
			if l.ID == t.Login {
				p.User, p.Password = l.User, l.Password.Reveal()
				if l.User == "" {
					p.Token = l.Password.Reveal()
				}
			}
		}
		out = append(
			out,
			probe.Check{
				Name:    c.Name,
				Every:   time.Duration(c.Every),
				Timeout: max(time.Duration(c.Timeout), time.Second),
				Target:  p,
				BeatKey: probe.BeatKey(c.ID),
			},
		)
	}
	return out
}

// Finds lists the apps a check would cover.
func (c Check) Finds(list []watch.Shown) (out []watch.Shown) {
	for _, a := range list {
		if c.fit(a.App, a.Facts) != rules.No {
			out = append(out, a)
		}
	}
	return out
}

// fit says whether the check covers an app. One full name and nothing else makes it
// that app's own check.
func (c Check) fit(a rules.App, f rules.Facts) rules.Fit {
	if c.Kind != "" || a.Host == Outside {
		if c.Kind != "" && a.Host == Outside && a.Name == c.Name {
			return rules.Own
		}
		return rules.No
	}
	m := c.Match
	if m.empty() || len(c.Hosts) > 0 && !slices.Contains(c.Hosts, a.Host) {
		return rules.No
	}
	if m.Rest {
		return rules.Rest
	}
	if len(m.Names) > 0 && !slices.ContainsFunc(m.Names, func(n string) bool { return strings.Contains(a.Name, n) }) {
		return rules.No
	}
	if m.Label != "" && !hasLabel(f.Labels, m.Label) || m.Env != "" && !hasEnv(f.Env, m.Env) {
		return rules.No
	}
	if len(m.Names) == 1 && m.Names[0] == a.Name && m.Label == "" && m.Env == "" {
		return rules.Own
	}
	return rules.Covers
}

func hasLabel(labels map[string]string, want string) bool {
	for k, v := range labels {
		if strings.Contains(k+"="+v, want) {
			return true
		}
	}
	return false
}

func hasEnv(env []string, want string) bool {
	return slices.ContainsFunc(env, func(e string) bool { return strings.Contains(e, want) })
}

// GroupOf names the group an app shows under: where it was placed, or else its check's
// group, and then its labels or the first word of its name, as the settings say.
func (s Settings) GroupOf(a rules.App, f rules.Facts, checkID string) string {
	if g := s.Groups.Placed[a.Host+"/"+a.Name]; g != "" {
		return g
	}
	for _, c := range s.Checks {
		if c.ID == checkID && c.Group != "" {
			return c.Group
		}
	}
	if s.Groups.By == "none" {
		return ""
	}
	space, _, cluster := strings.Cut(a.Name, "/")
	if cluster && a.Host != Outside && f.Labels["com.chowkidar.group"] == "" {
		return space // on Kubernetes, the namespace
	}
	if s.Groups.By == "label" {
		for _, l := range []string{"com.chowkidar.group", "sky.group", "com.docker.compose.project", "com.docker.stack.namespace"} {
			if g := f.Labels[l]; g != "" {
				return g
			}
		}
	}
	word, _, _ := strings.Cut(strings.ReplaceAll(a.Name, "_", "-"), "-")
	return word
}

// HostName is what a host is called, for logs and messages; an ID nothing has is its own name.
func (s Settings) HostName(id string) string {
	return cmp.Or(find(s.Hosts, func(h Host) bool { return h.ID == id }).Name, id)
}
