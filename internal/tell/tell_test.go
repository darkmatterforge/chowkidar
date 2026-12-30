package tell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/send"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

// scene plays decisions through a planner and writes down what each agent would see.
type scene struct {
	t    *testing.T
	d    *Planner
	s    settings.Settings
	now  time.Time
	edit bool  // the service can change messages
	fail error // what sending gives
	out  []string
}

var noon = time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)

func newScene(t *testing.T, level settings.Level, edit bool) *scene {
	s := settings.Defaults()
	s.Hosts = append(s.Hosts, settings.NewHost("edge", "Edge", "tcp://edge:2376"))
	s.Agents = []settings.Agent{{ID: "tg", Name: "Telegram", EveryCheck: true, Level: level}}
	return &scene{t: t, d: NewPlanner(), s: s, now: noon, edit: edit}
}

func (c *scene) hear(host, app string, k rules.Kind, why string, try int) {
	c.d.Hear(store.Entry{At: c.now, App: rules.App{Host: host, Name: app}, Event: rules.Event{Kind: k, Why: why, Try: try}}, "", c.s)
}

// wait lets time pass, second by second, sending what is due.
func (c *scene) wait(d time.Duration) {
	for end := c.now.Add(d); c.now.Before(end); c.now = c.now.Add(time.Second) {
		for _, j := range c.d.Due(c.s, c.now) {
			switch {
			case c.fail != nil:
				c.d.Done(j, "", c.fail, c.s, c.now)
			case j.Edit != "" && !c.edit:
				c.d.Done(j, "", send.ErrNoEdit, c.s, c.now)
			default:
				verb, ref := "new", ""
				if j.Edit != "" {
					verb = "change"
				} else if c.edit {
					ref = fmt.Sprint(len(c.out))
				}
				c.out = append(c.out, verb+": "+j.Message.Title)
				c.d.Done(j, ref, nil, c.s, c.now)
			}
		}
	}
}

func (c *scene) want(lines ...string) {
	c.t.Helper()
	if !slices.Equal(c.out, lines) {
		c.t.Errorf("sent:\n  %s\nwant:\n  %s", strings.Join(c.out, "\n  "), strings.Join(lines, "\n  "))
	}
}

// stubborn is a problem that uses up its tries, and is fixed by hand much later.
func (c *scene) stubborn() {
	c.hear("local", "sonarr", rules.SawFailing, "unhealthy", 0)
	for i := 1; i <= 3; i++ {
		c.hear("local", "sonarr", rules.Fix, "unhealthy", i)
		c.wait(time.Minute)
	}
	c.hear("local", "sonarr", rules.GaveUp, "unhealthy, all recovery attempts used", 3)
	c.wait(10 * time.Minute)
	c.hear("local", "sonarr", rules.Recovered, "", 3)
	c.wait(time.Minute)
}

func TestOnlyWhenNeeded(t *testing.T) {
	c := newScene(t, settings.OnlyWhenNeeded, true)
	c.stubborn()
	c.want("new: sonarr needs attention", "change: sonarr recovered")
	if len(c.d.Threads)+len(c.d.Problems) != 0 {
		t.Errorf("nothing should be left: %+v", c.d)
	}

	c = newScene(t, settings.OnlyWhenNeeded, true)
	c.hear("local", "sonarr", rules.SawFailing, "unhealthy", 0)
	c.hear("local", "sonarr", rules.Fix, "unhealthy", 1)
	c.wait(5 * time.Minute)
	c.hear("local", "sonarr", rules.Recovered, "", 1)
	c.wait(time.Hour)
	c.want() // it fixed itself
}

func TestACheckWithoutALimitStillAsksForHelp(t *testing.T) {
	c := newScene(t, settings.OnlyWhenNeeded, true)
	c.s.Checks = []settings.Check{settings.NewCheck("", "Everything")}
	c.s.Checks[0].MaxTries = 0
	c.hear("local", "sonarr", rules.SawFailing, "unhealthy", 0)
	for i := 1; i <= 6; i++ {
		c.hear("local", "sonarr", rules.Fix, "unhealthy", i)
		c.wait(time.Minute)
		if i == 3 {
			c.want() // the third one may still help
		}
	}
	c.want("new: sonarr needs attention") // once, however often it is tried again
	c.hear("local", "sonarr", rules.Recovered, "", 6)
	c.wait(time.Minute)
	c.want("new: sonarr needs attention", "change: sonarr recovered")

	c = newScene(t, settings.OnlyWhenNeeded, true)
	c.s.Checks = []settings.Check{settings.NewCheck("", "Patient")}
	c.s.Checks[0].MaxTries = 9
	c.hear("local", "sonarr", rules.SawFailing, "unhealthy", 0)
	c.hear("local", "sonarr", rules.Fix, "unhealthy", 5)
	c.wait(time.Hour)
	c.want() // it says so itself when its tries are used up
}

func TestEveryProblem(t *testing.T) {
	c := newScene(t, settings.EveryProblem, true)
	c.stubborn()
	c.want(
		"new: sonarr is unhealthy", "change: sonarr is unhealthy", "change: sonarr is unhealthy",
		"change: sonarr needs attention", // the first message keeps telling the truth
		"new: sonarr needs attention",    // and a new one makes the phone ring
		"change: sonarr recovered", "change: sonarr recovered",
	)

	c = newScene(t, settings.EveryProblem, false) // such as email: one at the start, one at the end
	c.stubborn()
	c.want("new: sonarr is unhealthy", "new: sonarr needs attention", "new: sonarr recovered")

	c = newScene(t, settings.EveryProblem, true)
	c.hear("local", "sonarr", rules.SawFailing, "unhealthy", 0)
	c.wait(20 * time.Second)
	c.hear("local", "sonarr", rules.Recovered, "", 0)
	c.wait(time.Minute)
	c.want() // a blip is not worth a message
}

func TestEverythingWithoutChanges(t *testing.T) {
	c := newScene(t, settings.Everything, false)
	c.stubborn()
	c.want(
		"new: sonarr is unhealthy",
		"new: sonarr is unhealthy",
		"new: sonarr is unhealthy",
		"new: sonarr needs attention",
		"new: sonarr recovered",
	)
}

func TestTogetherIsOneMessage(t *testing.T) {
	c := newScene(t, "", true)
	for _, n := range []string{"plex", "radarr", "sonarr"} {
		c.hear("local", n, rules.GaveUp, "unhealthy", 3)
		c.wait(2 * time.Second)
	}
	c.wait(time.Minute)
	c.hear("local", "plex", rules.Recovered, "", 3)
	c.wait(time.Minute)
	c.hear("local", "radarr", rules.Recovered, "", 3)
	c.hear("local", "sonarr", rules.Recovered, "", 3)
	c.wait(time.Minute)
	c.want("new: 3 apps need attention", "change: 2 of 3 apps need attention", "change: All 3 apps recovered")

	c = newScene(t, "", true)
	c.s.Messages.Separate = true
	c.hear("local", "plex", rules.GaveUp, "x", 3)
	c.hear("local", "sonarr", rules.GaveUp, "x", 3)
	c.wait(time.Minute)
	c.want("new: plex needs attention", "new: sonarr needs attention")
}

func TestHostDown(t *testing.T) {
	c := newScene(t, "", true)
	c.hear("edge", "", rules.LostSight, "no route", 0)
	c.wait(20 * time.Second)
	c.hear("edge", "", rules.SeenAgain, "", 0)
	c.wait(time.Minute)
	c.want() // back before its 30 seconds were up

	c.hear("edge", "", rules.LostSight, "no route", 0)
	c.wait(5 * time.Minute)
	c.hear("edge", "", rules.SeenAgain, "", 0)
	c.wait(time.Minute)
	c.want("new: Edge is unreachable", "change: Edge is back online")
}

func TestNight(t *testing.T) {
	c := newScene(t, settings.EveryProblem, false)
	c.now = time.Date(2027, 3, 1, 23, 0, 0, 0, time.UTC)
	c.hear("local", "plex", rules.SawFailing, "unhealthy", 0)
	c.wait(time.Hour)
	c.want() // it can wait
	c.hear("local", "plex", rules.GaveUp, "unhealthy", 3)
	c.wait(time.Hour)
	c.want("new: plex needs attention") // this can't
	c.hear("local", "plex", rules.Recovered, "", 3)
	c.wait(4 * time.Hour)
	c.want("new: plex needs attention") // good news keeps until morning
	c.wait(2*time.Hour + time.Minute)
	c.want("new: plex needs attention", "new: plex recovered")
}

func TestReminders(t *testing.T) {
	c := newScene(t, "", true)
	c.hear("local", "plex", rules.GaveUp, "unhealthy", 3)
	c.wait(9 * time.Hour) // noon to nine
	c.want("new: plex needs attention", "new: Reminder: plex needs attention", "new: Reminder: plex needs attention")
	c.hear("local", "plex", rules.Held, "paused manually", 3)
	c.wait(9 * time.Hour)
	if len(c.out) != 4 || c.out[3] != "change: plex is no longer monitored" {
		t.Errorf("pausing the app must end the reminders: %q", c.out)
	}
}

func TestLimitsNeverHoldBackWhatNeedsYou(t *testing.T) {
	burst := func(drop bool) *scene {
		c := newScene(t, settings.EveryProblem, false)
		c.s.Agents[0].DailyLimit, c.s.Agents[0].DropQuietly = 2, drop
		for i := range 4 {
			c.hear("local", fmt.Sprintf("app%d", i), rules.SawFailing, "unhealthy", 0)
			c.wait(time.Minute)
		}
		c.hear("local", "app3", rules.GaveUp, "unhealthy", 3)
		c.wait(time.Minute)
		return c
	}
	for _, drop := range []bool{true, false} {
		c := burst(drop)
		c.want("new: app0 is unhealthy", "new: app1 is unhealthy", "new: app3 needs attention")
		if paused := !c.d.agent("tg").PausedUntil.IsZero(); paused == drop {
			t.Errorf("drop=%v paused=%v", drop, paused)
		}
	}
}

func TestSendingIsTriedAgain(t *testing.T) {
	c := newScene(t, "", true)
	c.fail = errors.New("no network")
	c.hear("local", "plex", rules.GaveUp, "unhealthy", 3)
	c.wait(30 * time.Minute)
	if c.d.agent("tg").Trouble != "no network" {
		t.Error("the trouble should show")
	}
	c.fail = nil
	c.wait(15 * time.Minute)
	c.want("new: plex needs attention")
	if c.d.agent("tg").Trouble != "" {
		t.Error("and go away again")
	}

	c.s.Agents[0].PauseOnFull, c.s.Agents[0].Level = true, settings.EveryProblem
	c.fail = send.BusyError{After: time.Minute}
	c.hear("local", "sonarr", rules.SawFailing, "unhealthy", 0)
	c.wait(2 * time.Minute)
	if until := c.d.agent("tg").PausedUntil; until.Hour() != 0 {
		t.Errorf("paused until %v, want midnight", until)
	}
}

func TestAProblemThatComesBackIsANewMessage(t *testing.T) {
	c := newScene(t, "", false)
	c.hear("local", "plex", rules.GaveUp, "unhealthy", 3)
	c.wait(time.Minute)
	c.hear("local", "plex", rules.Recovered, "", 3)
	c.hear("local", "plex", rules.GaveUp, "unhealthy", 3)
	c.wait(time.Minute)
	c.want("new: plex needs attention", "new: plex recovered", "new: plex needs attention")
}

func TestWhoHears(t *testing.T) {
	s := settings.Defaults()
	s.Agents = []settings.Agent{{ID: "all", EveryCheck: true}, {ID: "one"}, {ID: "none"}}
	c := settings.NewCheck("c", "Media")
	c.Tell = []string{"one"}
	s.Checks = []settings.Check{c}
	app := rules.App{Host: "local", Name: "plex"}
	if got := listeners(app, "c", s); !slices.Equal(got, []string{"all", "one"}) {
		t.Error(got)
	}
	if got := listeners(app, "other", s); !slices.Equal(got, []string{"all"}) {
		t.Error(got)
	}
	s.Hosts[0].Tell = []string{"none"}
	if got := listeners(rules.App{Host: "local"}, "", s); !slices.Equal(got, []string{"none"}) {
		t.Error(got)
	}
}

func TestWords(t *testing.T) {
	c := newScene(t, "", true)
	c.s.Server.WebAddress, c.s.Server.Name = "https://c.example/", "tower"
	c.s.Agents[0].Wording = map[string]settings.Words{
		"containerRecovered": {Title: "{{.ContainerName}} OK", Text: "after {{.Cycle}} on {{.ExternalHostname}}, {{.BaseURL}}"},
		"retryLimit":         {Text: "{{.Broken"},
	}
	c.hear("local", "my app", rules.GaveUp, "crashed with code 2", 3)
	th := &Thread{Agent: "tg", Problems: []string{"local/my app"}}
	m := c.d.write(c.s.Agents[0], th, c.s, c.now)
	if m.Title != "my app needs attention" || m.Text != "{{.Broken\nFrom tower." || m.Link != "https://c.example/apps/local/my%20app" ||
		m.Restart != m.Link+"?do=restart" ||
		m.Press == "" ||
		m.Tone != send.Bad {
		t.Errorf("%+v", m)
	}
	c.now = c.now.Add(6 * time.Minute)
	c.hear("local", "my app", rules.Recovered, "", 3)
	if m = c.d.write(c.s.Agents[0], th, c.s, c.now); m.Title != "my app OK" ||
		m.Text != "after 3 on tower, https://c.example/\nFrom tower." ||
		m.Restart+m.Press != "" ||
		m.Tone != send.Good {
		t.Errorf("%+v", m)
	}
	c.s.Agents[0].Wording = nil
	if m = c.d.write(c.s.Agents[0], th, c.s, c.now); m.Text != "Recovered after 3 attempts in 6 minutes. On Local Docker.\nFrom tower." {
		t.Errorf("%+v", m)
	}
}

func TestSummary(t *testing.T) {
	c := newScene(t, settings.SummaryOnly, true)
	c.now = time.Date(2027, 3, 2, 7, 59, 0, 0, time.UTC)
	c.d.Summary = "2027-03-01"
	if c.d.SummaryDue(c.s, c.now) || !c.d.SummaryDue(c.s, c.now.Add(time.Minute)) || c.d.SummaryDue(c.s, c.now.Add(time.Hour)) {
		t.Error("it is due once, at 08:00")
	}
	if NewPlanner().SummaryDue(c.s, noon) {
		t.Error("a new install has nothing to sum up")
	}
	from, web := noon.Add(-24*time.Hour), rules.App{Host: "local", Name: "web"}
	made := []store.Entry{
		{At: noon.Add(-time.Hour), App: web, Event: rules.Event{Kind: rules.Recovered}},
		{At: noon.Add(-2 * time.Hour), App: web, Event: rules.Event{Kind: rules.SawFailing}},
		{At: noon.Add(-48 * time.Hour), App: web, Event: rules.Event{Kind: rules.SawFailing}},
	}
	spans := []store.Span{
		{App: web, Since: from.Add(-time.Hour), Until: noon.Add(-6 * time.Hour), Mood: rules.Up},
		{App: web, Since: noon.Add(-6 * time.Hour), Until: noon, Mood: rules.Down},
	}
	m := c.d.Recap(made, spans, from, noon, nil, c.s)
	if m.Title != "Daily summary: 1 problem, 1 resolved" || m.Text != "web: 1 problem\n75.00% uptime over the last 24 hours" {
		t.Errorf("%+v", m)
	}
	if m = c.d.Recap(nil, nil, from, noon, nil, c.s); m.Title != "Daily summary: no problems" {
		t.Errorf("%+v", m)
	}
	c.now = noon
	c.hear("local", "web", rules.GaveUp, "unhealthy", 3)
	c.d.Announce(m, nil, c.s)
	c.wait(time.Minute)
	c.want("new: Daily summary: no problems") // and nothing else for this agent
}

// recorder is a service that remembers what it was given.
type recorder struct{ got []string }

func (r *recorder) Post(_ context.Context, m send.Message) (string, error) {
	r.got = append(r.got, "new: "+m.Title)
	return "1", nil
}

func (r *recorder) Edit(_ context.Context, _ string, m send.Message) error {
	r.got = append(r.got, "change: "+m.Title)
	return nil
}

func TestRunnerCarriesOnAfterARestart(t *testing.T) {
	file, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	c, svc := newScene(t, "", true), &recorder{}
	c.s.Messages.Quiet, c.s.Messages.SayStart = false, true
	runner := func() *Runner {
		r, err := NewRunner(t.Context(), file, func() settings.Settings { return c.s }, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		r.service = func(settings.Agent) (send.Service, error) { return svc, nil }
		return r
	}
	plex := rules.App{Host: "local", Name: "plex"}
	start := time.Now()
	first := runner()
	first.Hear(store.Entry{At: start, App: plex, Event: rules.Event{Kind: rules.GaveUp, Why: "unhealthy"}}, "")
	first.round(t.Context(), start.Add(time.Minute))

	second := runner()
	second.Started()
	second.round(t.Context(), start.Add(2*time.Minute))
	second.Hear(store.Entry{At: start.Add(3 * time.Minute), App: plex, Event: rules.Event{Kind: rules.Recovered}}, "")
	second.round(t.Context(), start.Add(3*time.Minute))
	if want := "new: plex needs attention|new: Chowkidar has started|change: plex recovered"; strings.Join(svc.got, "|") != want {
		t.Errorf("%q", svc.got)
	}
	if err := second.Test(t.Context(), c.s.Agents[0]); err != nil || svc.got[3] != "new: Test from Chowkidar" {
		t.Error(err, svc.got)
	}
	if trouble, _ := second.Trouble(); len(trouble) != 0 {
		raw := trouble
		t.Error(raw)
	}
}
