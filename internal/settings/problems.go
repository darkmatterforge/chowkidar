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

// Problems lists everything that is wrong, each as a sentence saying what to change.
func (s Settings) Problems() []string {
	var out []string
	say := func(wrong bool, format string, args ...any) {
		if wrong {
			out = append(out, fmt.Sprintf(format, args...))
		}
	}
	oneOf := func(what, v string, of ...string) {
		say(!slices.Contains(of, v), "%s can be %s, not %q.", what, strings.Join(of, ", "), v)
	}
	clock := func(what, v string) {
		_, err := time.Parse("15:04", v)
		say(err != nil, "%s needs a time like 03:00, not %q.", what, v)
	}

	_, err := time.LoadLocation(s.Server.ScheduleZone)
	say(err != nil, "The time zone for schedules, %q, isn't one I know.", s.Server.ScheduleZone)
	say(s.Server.SideBySide < 1, "At least one fix must be able to run at a time.")
	oneOf("The graph type", s.Look.Graph, "cards", "table", "grid")
	oneOf("How new apps join a group", s.Groups.By, "label", "word", "none")
	oneOf("The theme", s.Look.Theme, "auto", "light", "dark")
	say(s.Look.RefreshEvery < Span(5*time.Second), "The dashboard can refresh every 5 seconds at most.")
	say(!s.SignIn.Off && s.SignIn.User != "" && s.SignIn.Hash == "", "The sign-in needs a password.")

	if sso := s.SignIn.SSO; sso.On {
		u, err := url.Parse(sso.Issuer)
		say(err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http", "Single sign-on needs the address of your sign-in server, starting with https://.")
		say(sso.ClientID == "", "Single sign-on needs the client ID your sign-in server gave you.")
		say(!sso.Everyone && len(sso.People) == 0, "Say who may enter with single sign-on, or let everyone in that your sign-in server lets through.")
	}
	for _, k := range s.SignIn.Keys {
		say(k.Name == "", "Give every key a name.")
		oneOf("What the key "+k.Name+" may do", k.May, MayLook, MayAct)
	}

	hosts, agents := map[string]bool{}, map[string]bool{}
	for _, h := range s.Hosts {
		say(h.Name == "", "Give every host a name.")
		oneOf("What kind of host "+h.Name+" is", h.Kind, Docker, Kubernetes)
		if h.Kind == Kubernetes {
			say(h.Address != "" && !strings.HasPrefix(h.Address, "https://"), "The address of %s must start with https://.", h.Name)
			say(h.Address != "" && h.Token == "" && h.Cert == "", "%s needs a token.", h.Name)
			say(slices.ContainsFunc(h.Namespaces, func(n string) bool { return !namespace.MatchString(n) }), "One of the namespaces of %s isn't a valid name.", h.Name)
		} else {
			say(h.Address == "", "%s needs an address.", h.Name)
		}
		say(hosts[h.ID] || h.ID == "", "Two hosts share the ID %q.", h.ID)
		say((h.Cert == "") != (h.Key == ""), "%s needs both its client certificate and its key, or neither.", h.Name)
		say(h.LookEvery < Span(time.Second) || h.LookTimeout < Span(time.Second), "%s needs times of at least a second.", h.Name)
		hosts[h.ID] = true
	}
	for _, a := range s.Agents {
		say(a.Name == "", "Give every agent a name.")
		say(agents[a.ID] || a.ID == "", "Two agents share the ID %q.", a.ID)
		if a.Level != "" {
			oneOf("What "+a.Name+" gets", string(a.Level), string(OnlyWhenNeeded), string(EveryProblem), string(Everything), string(SummaryOnly))
		}
		agents[a.ID] = true
	}
	logins := map[string]bool{}
	for _, l := range s.Logins {
		say(l.Name == "", "Give every saved login a name.")
		logins[l.ID] = true
	}
	checks, outside := map[string]bool{}, map[string]bool{}
	for _, c := range s.Checks {
		say(c.Name == "", "Give every check a name.")
		say(checks[c.ID] || c.ID == "", "Two checks share the ID %q.", c.ID)
		say(!c.Off && c.Kind == "" && c.Match.empty(), "%s must say which containers it covers.", c.Name)
		oneOf("The fix of "+c.Name, c.Action, "", "restart", "start", "stop", "script")
		say(!c.Off && c.Action == "script" && strings.TrimSpace(c.Script) == "", "%s runs a script, but there is none.", c.Name)
		say(c.Every < Span(5*time.Second), "%s can check every 5 seconds at most.", c.Name)
		say(c.BadChecks < 1 || c.GoodChecks < 1, "%s needs at least one bad and one good check to decide.", c.Name)
		say(c.MaxTries < 0 || c.GiveUpAfter < 0 || c.Wait < 0 || c.ForgetAfter < 0, "%s has a negative number.", c.Name)
		say(c.Timeout < Span(time.Second), "%s needs a time limit of at least a second.", c.Name)
		say(c.MemoryBelow < 0 || c.MemoryBelow > 100, "%s needs a memory limit between 1%% and 100%%.", c.Name)
		if c.Kind != "" {
			oneOf("The kind of "+c.Name, c.Kind, probe.Kinds()...)
			t := c.Target
			say(t.Address == "" && c.Kind != "script" && c.Kind != "heartbeat", "%s needs an address.", c.Name)
			say(c.Kind == "tcp" && t.Port == "" && !hasPort(t.Address), "%s needs a port.", c.Name)
			say(c.Kind == "script" && strings.TrimSpace(t.Script) == "", "%s runs a script, but there is none.", c.Name)
			say(t.Login != "" && !logins[t.Login], "%s uses a saved login that isn't there any more.", c.Name)
			say(outside[c.Name], "Two checks outside Docker are both called %s.", c.Name)
			say(c.Action == "restart" && c.FixApp.Name == "", "%s must say which container to restart.", c.Name)
			outside[c.Name] = true
		}
		for _, id := range c.Hosts {
			say(!hosts[id], "%s is for a host that isn't there any more.", c.Name)
		}
		for _, id := range c.Tell {
			say(!agents[id], "%s tells an agent that isn't there any more.", c.Name)
		}
		checks[c.ID] = true
	}
	for _, w := range s.Windows {
		_, err := maintenance.Normalize(w)
		say(err != nil, "The maintenance window %s isn't right: %v.", w.Title, err)
	}
	for _, r := range s.Registries {
		say(r.Address == "", "The registry %s needs an address.", r.Name)
	}

	oneOf("When to message you", string(s.Messages.Level), string(OnlyWhenNeeded), string(EveryProblem), string(Everything))
	if s.Messages.Quiet {
		clock("The start of the quiet time", s.Messages.QuietFrom)
		clock("The end of the quiet time", s.Messages.QuietTo)
	}
	if s.Messages.Summary {
		clock("The daily summary", s.Messages.SummaryAt)
	}
	oneOf("What to do with a new version", s.Updates.Do, "install", "ask", "tell")
	for app, do := range s.Updates.Apps {
		oneOf("What to do with new versions of "+app, do, "install", "ask", "tell", "ignore")
	}
	oneOf("How often to install updates", s.Updates.Install, "day", "week", "month", "cron")
	if s.Updates.Install == "cron" {
		say(!gronx.IsValid(s.Updates.Cron), "The cron schedule for updates, %q, can't be read.", s.Updates.Cron)
	} else {
		clock("Installing updates", s.Updates.At)
	}
	say(s.Data.KeepHistory < day, "History is kept for at least a day.")
	oneOf("The log detail", s.Data.LogLevel, "debug", "info", "warn", "error")
	return out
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
