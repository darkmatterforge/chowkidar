package settings

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/maintenance"
	"chowkidar/internal/rules"
	"chowkidar/internal/secret"
	"chowkidar/internal/store"
)

func full() Settings {
	s := Defaults()
	c := NewCheck("c1", "Media")
	c.Match.Names = []string{"plex", "sonarr"}
	s.Checks = []Check{c}
	s.Agents = []Agent{{ID: "a1", Name: "Telegram", Service: "telegram", Details: map[string]secret.Text{"bottoken": "hunter2"}}}
	s.SignIn.People = []Person{Owner("admin", "hunter2hash")}
	return s
}

func TestDefaultsMakeSense(t *testing.T) {
	if p := Defaults().Problems(); len(p) > 0 {
		t.Error(p)
	}
	if p := full().Problems(); len(p) > 0 {
		t.Error(p)
	}
}

func TestProblemsSayWhatToChange(t *testing.T) {
	for want, spoil := range map[string]func(*Settings){
		"at least one container to match":         func(s *Settings) { s.Checks[0].Match = Match{} },
		"notifies an agent that no longer exists": func(s *Settings) { s.Checks[0].Tell = []string{"gone"} },
		"host that no longer exists":              func(s *Settings) { s.Checks[0].Hosts = []string{"gone"} },
		"needs a script":                          func(s *Settings) { s.Checks[0].Action = "script" },
		"share the ID":                            func(s *Settings) { s.Checks = append(s.Checks, s.Checks[0]) },
		"both its client":                         func(s *Settings) { s.Hosts[0].Cert = "x" },
		"needs a time like 03:00":                 func(s *Settings) { s.Updates.At = "4pm" },
		"cron schedule":                           func(s *Settings) { s.Updates.Install = "cron" },
		"isn't recognized":                        func(s *Settings) { s.Server.ScheduleZone = "Mars/Base" },
		"must start with https":                   func(s *Settings) { s.Hosts[0].Kind, s.Hosts[0].Address = Kubernetes, "10.0.0.1:6443" },
		"needs a token":                           func(s *Settings) { s.Hosts[0].Kind, s.Hosts[0].Address = Kubernetes, "https://10.0.0.1:6443" },
		"isn't a valid name":                      func(s *Settings) { s.Hosts[0] = OwnCluster(); s.Hosts[0].Namespaces = []string{"../secrets"} },
		"maintenance window Broken ":              func(s *Settings) { s.Windows = []maintenance.Window{{Title: "Broken"}} },
	} {
		s := full()
		spoil(&s)
		if p := strings.Join(s.Problems(), " "); !strings.Contains(p, want) {
			t.Errorf("want %q in %q", want, p)
		}
	}
}

func keeper(t *testing.T) (*Keeper, *store.Store, *secret.Box) {
	t.Helper()
	file, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	box, _ := secret.NewBox("key")
	k, ok, err := Load(t.Context(), file, box)
	if err != nil || ok {
		t.Fatal(ok, err)
	}
	return k, file, box
}

func TestSavedSealedAndReadBack(t *testing.T) {
	k, file, box := keeper(t)
	want := full()
	if err := k.Change(t.Context(), func(s *Settings) error { *s = want; return nil }); err != nil {
		t.Fatal(err)
	}
	if doc, _, _ := file.Settings(t.Context()); strings.Contains(doc, "hunter2") || strings.Contains(doc, "plex") {
		t.Error("the file must be sealed")
	}
	raw, _ := json.Marshal(k.Get())
	if strings.Contains(string(raw), "hunter2") {
		t.Error("a web answer must not hold a secret")
	}
	again, ok, err := Load(t.Context(), file, box)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	a, _ := json.Marshal(again.Get())
	if string(a) != string(raw) || again.Get().Agents[0].Details["bottoken"].Reveal() != "hunter2" ||
		again.Get().SignIn.People[0].Hash != "hunter2hash" {
		t.Errorf("came back different:\n%s\n%s", a, raw)
	}
	other, _ := secret.NewBox("another key")
	if _, _, err := Load(t.Context(), file, other); err == nil {
		t.Error("the wrong key must stop the start, not wipe the settings")
	}
}

func TestABadChangeChangesNothing(t *testing.T) {
	k, _, _ := keeper(t)
	set := func(f func(*Settings) error) error { return k.Change(context.Background(), f) }
	if err := set(func(s *Settings) error { *s = full(); return nil }); err != nil {
		t.Fatal(err)
	}
	before := k.Get()
	var bad Invalid
	if err := set(func(s *Settings) error { s.Checks[0].Name = ""; return nil }); !errors.As(err, &bad) {
		t.Error(err)
	}
	if err := set(func(s *Settings) error { s.Checks[0].Name = "Half"; return errors.New("stop") }); err == nil {
		t.Error("the change's own error was lost")
	}
	if !reflect.DeepEqual(before, k.Get()) {
		t.Errorf("%+v", k.Get())
	}
}

func TestFit(t *testing.T) {
	plex := rules.App{Host: "tower", Name: "plex"}
	meta := rules.App{Host: "tower", Name: "plex-meta"}
	f := rules.Facts{Labels: map[string]string{"team": "media"}, Env: []string{"MODE=fast"}}
	for _, tc := range []struct {
		name string
		c    Check
		app  rules.App
		want rules.Fit
	}{
		{"its one full name", Check{Match: Match{Names: []string{"plex"}}}, plex, rules.Own},
		{"part of a name", Check{Match: Match{Names: []string{"plex"}}}, meta, rules.Covers},
		{"one of several", Check{Match: Match{Names: []string{"plex", "sonarr"}}}, plex, rules.Covers},
		{"another name", Check{Match: Match{Names: []string{"sonarr"}}}, plex, rules.No},
		{"another host", Check{Hosts: []string{"edge"}, Match: Match{Names: []string{"plex"}}}, plex, rules.No},
		{"a label", Check{Match: Match{Label: "team=media"}}, plex, rules.Covers},
		{"a variable's name", Check{Match: Match{Env: "MODE"}}, plex, rules.Covers},
		{"a variable's value", Check{Match: Match{Env: "MODE=slow"}}, plex, rules.No},
		{"every part must fit", Check{Match: Match{Names: []string{"plex"}, Label: "team=web"}}, plex, rules.No},
		{"whatever is left", Check{Match: Match{Rest: true}}, plex, rules.Rest},
		{"whatever is left, elsewhere", Check{Hosts: []string{"edge"}, Match: Match{Rest: true}}, plex, rules.No},
		{"nothing filled in", Check{}, plex, rules.No},
	} {
		if got := tc.c.fit(tc.app, f); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestGroupOf(t *testing.T) {
	s := full()
	a, f := rules.App{Host: "tower", Name: "web_api-1"}, rules.Facts{Labels: map[string]string{"com.docker.compose.project": "shop"}}
	steps := []struct {
		want string
		do   func()
	}{
		{"shop", func() {}},
		{"From check", func() { s.Checks[0].Group = "From check" }},
		{"Mine", func() { s.Groups.Placed = map[string]string{"tower/web_api-1": "Mine"} }},
	}
	for _, st := range steps {
		if st.do(); s.GroupOf(a, f, "c1") != st.want {
			t.Errorf("%q, want %q", s.GroupOf(a, f, "c1"), st.want)
		}
	}
	cluster := rules.Facts{Labels: map[string]string{"app.kubernetes.io/part-of": "argocd"}}
	if g := s.GroupOf(rules.App{Host: "home", Name: "gitops/server"}, cluster, ""); g != "gitops" {
		t.Error(g)
	}
	if g := s.GroupOf(rules.App{Name: "web_api-1"}, rules.Facts{}, ""); g != "web" {
		t.Error(g)
	}
}

func TestWatchCarriesTheRules(t *testing.T) {
	s := full()
	s.Checks[0].Paused, s.Checks[0].MaxTries = true, 7
	s.PausedApps = []App{{"tower", "plex"}}
	s.Windows = []maintenance.Window{{Title: "By hand", Active: true, Strategy: maintenance.WhenManual, Everything: true}}
	w := s.Watch(time.Now())
	if c := w.Checks[0]; !c.Paused || c.MaxTries != 7 || c.ForgetAfter != 30*time.Minute || len(w.PausedApps) != 1 || !w.Windows[0].All ||
		w.HostNames[Local] == "" {
		t.Errorf("%+v", w)
	}
}

func TestChecksOutsideDocker(t *testing.T) {
	s := full()
	c := NewCheck("site", "My shop")
	c.Kind, c.Action, c.Target = "http", "", Target{
		Address: "https://shop.example",
		Login:   "l1",
		Expect:  map[string]string{"status": "200"},
	}
	s.Checks, s.Logins = append(s.Checks, c), []Login{{ID: "l1", Name: "Shop", Password: "tok"}}
	if p := s.Problems(); len(p) > 0 {
		t.Fatal(p)
	}
	if got := s.Probes(); len(got) != 1 || got[0].Target.Token != "tok" || got[0].Target.Expect["status"] != "200" {
		t.Errorf("%+v", got)
	}
	site := rules.App{Host: Outside, Name: "My shop"}
	if s.Checks[1].fit(site, rules.Facts{}) != rules.Own ||
		s.Checks[0].fit(rules.App{Host: Outside, Name: "plex"}, rules.Facts{}) != rules.No ||
		c.fit(rules.App{Host: Local, Name: "My shop"}, rules.Facts{}) != rules.No {
		t.Error("checks for containers and for the outside must not mix")
	}
	for want, spoil := range map[string]func(*Check){
		"needs an address":     func(c *Check) { c.Target.Address = "" },
		"needs a port":         func(c *Check) { c.Kind = "tcp" },
		"no longer exist":      func(c *Check) { c.Target.Login = "gone" },
		"needs a container to": func(c *Check) { c.Action = "restart" },
		"not \"tea\"":          func(c *Check) { c.Kind = "tea" },
	} {
		bad := s
		bad.Checks = append([]Check(nil), s.Checks...)
		spoil(&bad.Checks[1])
		if p := strings.Join(bad.Problems(), " "); !strings.Contains(p, want) {
			t.Errorf("want %q in %q", want, p)
		}
	}
}

func TestAClusterNeedsNothingInsideIt(t *testing.T) {
	s := Defaults()
	s.Hosts = []Host{OwnCluster()}
	if p := s.Problems(); len(p) > 0 {
		t.Error(p)
	}
	if !s.Watch(time.Now()).HandsOff[Local] {
		t.Error("checks only tell on Kubernetes until someone lets them fix")
	}
	if g := s.GroupOf(rules.App{Host: Local, Name: "media/plex-web"}, rules.Facts{}, ""); g != "media" {
		t.Error(g)
	}
}
