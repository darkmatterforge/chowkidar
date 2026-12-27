package legacy

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/maintenance"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
)

// Setup reads the old files and returns the new settings, with a note for each thing
// that works differently or could not come along.
func Setup(dir string, getenv func(string) string, box *secret.Box) (settings.Settings, []string, error) {
	f, err := read(dir, getenv)
	if err != nil {
		return settings.Settings{}, nil, err
	}
	m := mover{old: f, box: box, new: settings.Defaults()}
	m.server()
	m.signIn()
	m.agents()
	m.hosts()
	m.checks()
	m.windows()
	return m.new, m.notes, nil
}

type mover struct {
	old   oldFiles
	new   settings.Settings
	box   *secret.Box
	notes []string
}

func (m *mover) note(format string, args ...any) {
	m.notes = append(m.notes, fmt.Sprintf(format, args...))
}

func seconds(n int, or settings.Span) settings.Span {
	if n <= 0 {
		return or
	}
	return settings.Span(time.Duration(n) * time.Second)
}

func or[T comparable](v, other T) T {
	var zero T
	if v == zero {
		return other
	}
	return v
}

// secret opens a sealed value. One that can't be opened is left out and noted.
func (m *mover) secret(what, v string) secret.Text {
	plain, err := m.box.Open(v)
	if err != nil {
		m.note("%s couldn't be decrypted, so please enter it again.", what)
		return ""
	}
	return secret.Text(plain)
}

func (m *mover) server() {
	o, s := m.old.config, &m.new.Server
	s.WebAddress, s.Name = o.PrimaryBaseURL, o.ExternalHostname
	s.SideBySide = max(o.WorkerCount, 1)
	s.StartDelay = seconds(o.StartupDelaySeconds, 0)
	s.WebTimeout = seconds(o.HTTPClientTimeoutSeconds, s.WebTimeout)
	s.IdleConns, s.IdlePerHost = or(o.HTTPMaxIdleConns, s.IdleConns), or(o.HTTPMaxIdleConnsPerHost, s.IdlePerHost)
	s.IdleFor = seconds(o.HTTPIdleConnTimeoutSeconds, s.IdleFor)
	if o.ServerTimezone != "UTC" { // what every old install had, so nobody chose it
		s.ScheduleZone = m.zone(o.ServerTimezone, s.ScheduleZone)
	}

	l := &m.new.Look
	l.Zone = m.zone(o.DisplayTimezone, "")
	l.Graph = known(o.DashboardLayout, l.Graph, "cards", "table", "grid")
	l.Theme = known(o.Theme, l.Theme, "auto", "light", "dark")
	l.RefreshEvery = max(seconds(o.DashboardRefreshSeconds, l.RefreshEvery), settings.Span(5*time.Second))

	d := &m.new.Data
	d.LogLevel = known(strings.ToLower(o.LogLevel), d.LogLevel, "debug", "info", "warn", "error")
	d.LogToFile = o.LogToFile
	if o.LogRetentionDays > 0 {
		d.KeepLogs = settings.Span(time.Duration(o.LogRetentionDays) * 24 * time.Hour)
	}
	for _, sc := range m.old.scripts {
		m.new.Scripts = append(m.new.Scripts, settings.Script{ID: sc.ID, Name: sc.Name, Path: sc.Path, Off: !sc.Enabled})
	}
}

func known(v, other string, of ...string) string {
	if slices.Contains(of, v) {
		return v
	}
	return other
}

func (m *mover) zone(z, other string) string {
	if z == "" || strings.EqualFold(z, "auto") {
		return other
	}
	if _, err := time.LoadLocation(z); err != nil {
		m.note("The time zone %q isn't one I know, so it was left out.", z)
		return other
	}
	return z
}

func (m *mover) signIn() {
	if o := m.old.signIn; o != nil {
		m.new.SignIn.Off = !o.Enabled
		if o.Username != "" && o.Hash != "" {
			m.new.SignIn.People = []settings.Person{settings.Owner(o.Username, o.Hash)}
		}
	}
}

// oldMessages names the old messages the way the new wording editor does.
var oldMessages = []string{"bootUp", "unhealthyDetected", "retrying", "cooldown", "containerRecovered", "actionFailed", "retryLimit"}

func (m *mover) agents() {
	for _, o := range m.old.agents {
		a := settings.Agent{
			ID: o.ID, Name: or(o.Name, o.ID), Service: o.Provider, Off: !o.Enabled, EveryCheck: o.IsDefault,
			BurstLimit: o.BurstLimit, BurstWindow: seconds(o.BurstWindowMinutes*60, 0), DailyLimit: o.DailyLimit,
			DropQuietly: o.OnLimitAction == "drop", PauseOnFull: o.AutoSuspendOnError, PausedUntil: o.SuspendedUntil,
			Details: map[string]secret.Text{}, Wording: map[string]settings.Words{},
		}
		for k, v := range o.Details {
			if v != "" {
				a.Details[k] = m.secret(a.Name+"'s "+k, v)
			}
		}
		if len(a.Details) == 0 && o.Service != "" {
			a.Service, a.Details["address"] = "address", m.secret(a.Name+"'s address", o.Service)
		}
		for _, w := range []oldWords{o.Templates, m.old.words[o.ID]} {
			for _, k := range oldMessages {
				if w.Texts[k] != "" || w.Titles[k] != "" {
					a.Wording[k] = settings.Words{Title: w.Titles[k], Text: w.Texts[k]}
				}
			}
		}
		m.new.Agents = append(m.new.Agents, a)
	}
	c := m.old.config
	m.new.Messages.SayStart, m.new.Messages.StartTell = c.BootNotification, m.agentIDs("The start message", c.BootNotificationProfiles)
	if len(m.new.Agents) > 0 {
		m.note("You now get one message for each problem, and only when you're needed. Settings, Notifications changes that.")
	}
}

func (m *mover) agentIDs(who string, ids []string) (out []string) {
	for _, id := range ids {
		if slices.ContainsFunc(m.new.Agents, func(a settings.Agent) bool { return a.ID == id }) {
			out = append(out, id)
		} else if id != "" {
			m.note("%s was sent to an agent that no longer exists, so that was left out.", who)
		}
	}
	return out
}

func (m *mover) hosts() {
	here := &m.new.Hosts[0]
	here.Address = or(m.old.config.DockerSocketPath, here.Address)
	here.LookTimeout = seconds(m.old.config.DockerPingTimeoutSeconds, here.LookTimeout)
	for _, o := range m.old.hosts {
		if o.ID == settings.Local || o.Endpoint == "" {
			continue
		}
		h := settings.NewHost(o.ID, or(o.Name, o.ID), o.Endpoint)
		h.Off, h.SkipVerify, h.Tell = !o.Enabled, o.SkipVerify, m.agentIDs(h.Name, o.Notifications)
		h.CA, h.Cert, h.Key = m.secret(h.Name+"'s CA certificate", o.CA), m.secret(h.Name+"'s client certificate", o.Cert), m.secret(h.Name+"'s client key", o.Key)
		if (h.Cert == "") != (h.Key == "") {
			h.Cert, h.Key = "", "" // one is no use without the other
		}
		h.DownText, h.BackText = o.DownTemplate, o.RecoveryTemplate
		h.LookEvery, h.LookTimeout = seconds(o.MonitorIntervalSeconds, h.LookEvery), seconds(o.PingTimeoutSeconds, h.LookTimeout)
		h.OfflineAfter = seconds(o.OfflineConfirmSeconds, settings.Span(30*time.Minute)) // what 0 used to mean
		m.new.Hosts = append(m.new.Hosts, h)
	}
}

func (m *mover) checks() {
	jobs := m.old.jobs
	if c := m.old.config; !slices.ContainsFunc(jobs, func(j oldJob) bool { return j.Enabled }) && c.ContainerNameFilter+c.ContainerLabelFilter+c.ContainerEnvVarFilter != "" {
		// Without a job that was on, these filters used to apply.
		jobs = append(jobs, oldJob{
			ID: "global", Name: "Containers from the old filters", Enabled: true, Action: c.Action, StartExited: c.StartExited,
			ContainerNameFilter: c.ContainerNameFilter, ContainerLabelFilter: c.ContainerLabelFilter, ContainerEnvVarFilter: c.ContainerEnvVarFilter,
		})
	}
	endless := 0
	for _, j := range jobs {
		c := settings.NewCheck(j.ID, or(j.Name, j.ID))
		c.Off, c.Group, c.HealthScript, c.StartStopped = !j.Enabled, j.Group, j.HealthCheckScript, j.StartExited
		c.Tell = m.agentIDs(c.Name, j.Notifications)
		c.Match = settings.Match{Names: list(j.ContainerNameFilter), Label: j.ContainerLabelFilter, Env: j.ContainerEnvVarFilter}
		c.Action, c.Script = or(strings.ToLower(j.Action), "restart"), j.Script
		switch c.Action {
		case "none":
			c.Action = ""
		case "run-script":
			c.Action = "script"
		}
		if j.MonitorIntervalSeconds >= 5 {
			c.Every = seconds(j.MonitorIntervalSeconds, c.Every)
		}
		c.BadChecks = 1 // it used to act on the first one
		c.GoodChecks = or(j.StableScansRequired, c.GoodChecks)
		c.Wait = seconds(j.PostActionWaitSeconds, c.Every) // what 0 really did
		c.Timeout = max(seconds(j.ActionTimeoutSeconds, seconds(m.old.config.ActionTimeoutSeconds, c.Timeout)), settings.Span(5*time.Second))
		c.MaxTries, c.GiveUpAfter = j.RetryCount, seconds(j.MaxMonitoringDurationMinutes*60, 0)
		if c.GiveUpAfter > 0 {
			c.MaxTries = 0 // the time limit used to win over the number
		}
		if c.MaxTries == 0 && c.GiveUpAfter == 0 && c.Action != "" {
			endless++
		}
		for _, id := range append(j.DockerHostIDs, j.DockerHostID) {
			switch {
			case id == "" || slices.Contains(c.Hosts, id):
			case slices.ContainsFunc(m.new.Hosts, func(h settings.Host) bool { return h.ID == id }):
				c.Hosts = append(c.Hosts, id)
			default:
				m.note("%s was for a Docker host that no longer exists. It is turned off until you pick one.", c.Name)
				c.Off = true
			}
		}
		if c.Action == "script" && strings.TrimSpace(c.Script) == "" && m.old.config.RunScriptPath != "" {
			c.Script = fmt.Sprintf("exec %q \"$@\"\n", m.old.config.RunScriptPath)
		}
		if !c.Off && (len(c.Match.Names) == 0 && c.Match.Label == "" && c.Match.Env == "" || c.Action == "script" && c.Script == "") {
			m.note("%s was missing its containers or its script, so it is turned off.", c.Name)
			c.Off = true
		}
		m.new.Checks = append(m.new.Checks, c)
	}
	if endless > 0 {
		m.note("%d of your checks keep trying without a limit, as before. You can give them one in Settings, Checks.", endless)
	}
}

func list(csv string) (out []string) {
	for s := range strings.SplitSeq(csv, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (m *mover) windows() {
	for _, o := range m.old.windows {
		w, err := maintenance.Normalize(o)
		if err != nil {
			m.note("The maintenance window %q couldn't come along: %v.", o.Title, err)
			continue
		}
		m.new.Windows = append(m.new.Windows, w)
	}
}
