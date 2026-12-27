package settings

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adhocore/gronx"

	"chowkidar/internal/maintenance"
	"chowkidar/internal/probe"
)

// namespace is what Kubernetes allows as the name of one.
var namespace = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// findings gathers what is wrong, each as a sentence saying what to change.
type findings struct{ out []string }

func (f *findings) say(wrong bool, format string, args ...any) {
	if wrong {
		f.out = append(f.out, fmt.Sprintf(format, args...))
	}
}

func (f *findings) oneOf(what, v string, of ...string) {
	f.say(!slices.Contains(of, v), "%s can be %s, not %q.", what, strings.Join(of, ", "), v)
}

func (f *findings) clock(what, v string) {
	_, err := time.Parse("15:04", v)
	f.say(err != nil, "%s needs a time like 03:00, not %q.", what, v)
}

// known are the IDs that checks may point to.
type known struct{ hosts, agents, logins map[string]bool }

// Problems lists everything that is wrong.
func (s Settings) Problems() []string {
	f := &findings{}
	s.Server.problems(f)
	s.Look.problems(f)
	f.oneOf("How new apps join a group", s.Groups.By, "label", "word", "none")
	s.SignIn.problems(f)
	ids := known{hosts: map[string]bool{}, agents: map[string]bool{}, logins: map[string]bool{}}
	for _, h := range s.Hosts {
		h.problems(f)
		f.say(ids.hosts[h.ID] || h.ID == "", "Two hosts share the ID %q.", h.ID)
		ids.hosts[h.ID] = true
	}
	for _, a := range s.Agents {
		a.problems(f)
		f.say(ids.agents[a.ID] || a.ID == "", "Two agents share the ID %q.", a.ID)
		ids.agents[a.ID] = true
	}
	for _, l := range s.Logins {
		f.say(l.Name == "", "Give every saved login a name.")
		ids.logins[l.ID] = true
	}
	checks, outside := map[string]bool{}, map[string]bool{}
	for _, c := range s.Checks {
		c.problems(f, ids)
		f.say(checks[c.ID] || c.ID == "", "Two checks share the ID %q.", c.ID)
		checks[c.ID] = true
		if c.Kind != "" {
			f.say(outside[c.Name], "Two checks outside Docker are both called %s.", c.Name)
			outside[c.Name] = true
		}
	}
	for _, w := range s.Windows {
		_, err := maintenance.Normalize(w)
		f.say(err != nil, "The maintenance window %s isn't right: %v.", w.Title, err)
	}
	for _, r := range s.Registries {
		f.say(r.Address == "", "The registry %s needs an address.", r.Name)
	}
	s.Messages.problems(f)
	s.Updates.problems(f)
	f.say(s.Data.KeepHistory < day, "History is kept for at least a day.")
	f.oneOf("The log detail", s.Data.LogLevel, "debug", "info", "warn", "error")
	return f.out
}

func (s Server) problems(f *findings) {
	_, err := time.LoadLocation(s.ScheduleZone)
	f.say(err != nil, "The time zone for schedules, %q, isn't one I know.", s.ScheduleZone)
	f.say(s.SideBySide < 1, "At least one fix must be able to run at a time.")
}

func (l Look) problems(f *findings) {
	f.oneOf("The graph type", l.Graph, "cards", "table", "grid")
	f.oneOf("The theme", l.Theme, "auto", "light", "dark")
	f.say(l.RefreshEvery < Span(5*time.Second), "The dashboard can refresh every 5 seconds at most.")
}

func (h Host) problems(f *findings) {
	f.say(h.Name == "", "Give every host a name.")
	f.oneOf("What kind of host "+h.Name+" is", h.Kind, Docker, Kubernetes)
	if h.Kind == Kubernetes {
		f.say(h.Address != "" && !strings.HasPrefix(h.Address, "https://"), "The address of %s must start with https://.", h.Name)
		f.say(h.Address != "" && h.Token == "" && h.Cert == "", "%s needs a token.", h.Name)
		f.say(
			slices.ContainsFunc(h.Namespaces, func(n string) bool { return !namespace.MatchString(n) }),
			"One of the namespaces of %s isn't a valid name.",
			h.Name,
		)
	} else {
		f.say(h.Address == "", "%s needs an address.", h.Name)
	}
	f.say((h.Cert == "") != (h.Key == ""), "%s needs both its client certificate and its key, or neither.", h.Name)
	f.say(h.LookEvery < Span(time.Second) || h.LookTimeout < Span(time.Second), "%s needs times of at least a second.", h.Name)
}

func (a Agent) problems(f *findings) {
	f.say(a.Name == "", "Give every agent a name.")
	if a.Level != "" {
		f.oneOf(
			"What "+a.Name+" gets",
			string(a.Level),
			string(OnlyWhenNeeded),
			string(EveryProblem),
			string(Everything),
			string(SummaryOnly),
		)
	}
}

func (c Check) problems(f *findings, ids known) {
	f.say(c.Name == "", "Give every check a name.")
	f.say(!c.Off && c.Kind == "" && c.Match.empty(), "%s must say which containers it covers.", c.Name)
	f.oneOf("The fix of "+c.Name, c.Action, "", "restart", "start", "stop", "script")
	f.say(!c.Off && c.Action == "script" && strings.TrimSpace(c.Script) == "", "%s runs a script, but there is none.", c.Name)
	f.say(c.Every < Span(5*time.Second), "%s can check every 5 seconds at most.", c.Name)
	f.say(c.BadChecks < 1 || c.GoodChecks < 1, "%s needs at least one bad and one good check to decide.", c.Name)
	f.say(c.MaxTries < 0 || c.GiveUpAfter < 0 || c.Wait < 0 || c.ForgetAfter < 0, "%s has a negative number.", c.Name)
	f.say(c.Timeout < Span(time.Second), "%s needs a time limit of at least a second.", c.Name)
	f.say(c.MemoryBelow < 0 || c.MemoryBelow > 100, "%s needs a memory limit between 1%% and 100%%.", c.Name)
	if c.Kind != "" {
		c.outsideProblems(f, ids)
	}
	f.say(!all(c.Hosts, ids.hosts), "%s is for a host that isn't there any more.", c.Name)
	f.say(!all(c.Tell, ids.agents), "%s tells an agent that isn't there any more.", c.Name)
}

// outsideProblems are those of a check on something that isn't a container.
func (c Check) outsideProblems(f *findings, ids known) {
	t := c.Target
	f.oneOf("The kind of "+c.Name, c.Kind, probe.Kinds()...)
	f.say(t.Address == "" && c.Kind != "script" && c.Kind != "heartbeat", "%s needs an address.", c.Name)
	f.say(c.Kind == "tcp" && t.Port == "" && !hasPort(t.Address), "%s needs a port.", c.Name)
	f.say(c.Kind == "script" && strings.TrimSpace(t.Script) == "", "%s runs a script, but there is none.", c.Name)
	f.say(t.Login != "" && !ids.logins[t.Login], "%s uses a saved login that isn't there any more.", c.Name)
	f.say(c.Action == "restart" && c.FixApp.Name == "", "%s must say which container to restart.", c.Name)
}

func (m Messages) problems(f *findings) {
	f.oneOf("When to message you", string(m.Level), string(OnlyWhenNeeded), string(EveryProblem), string(Everything))
	if m.Quiet {
		f.clock("The start of the quiet time", m.QuietFrom)
		f.clock("The end of the quiet time", m.QuietTo)
	}
	if m.Summary {
		f.clock("The daily summary", m.SummaryAt)
	}
}

func (u Updates) problems(f *findings) {
	f.oneOf("What to do with a new version", u.Do, "install", "ask", "tell")
	for app, do := range u.Apps {
		f.oneOf("What to do with new versions of "+app, do, "install", "ask", "tell", "ignore")
	}
	f.oneOf("How often to install updates", u.Install, "day", "week", "month", "cron")
	if u.Install == "cron" {
		f.say(!gronx.IsValid(u.Cron), "The cron schedule for updates, %q, can't be read.", u.Cron)
	} else {
		f.clock("Installing updates", u.At)
	}
}

func all(ids []string, there map[string]bool) bool {
	return !slices.ContainsFunc(ids, func(id string) bool { return !there[id] })
}

func isPage(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
}

func hasPort(address string) bool {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	_, err = strconv.ParseUint(port, 10, 16)
	return err == nil
}

func (m Match) empty() bool { return !m.Rest && len(m.Names) == 0 && m.Label == "" && m.Env == "" }
