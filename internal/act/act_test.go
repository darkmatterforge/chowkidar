package act

import (
	"context"
	"strings"
	"testing"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

type host struct{ did []string }

func (h *host) Act(_ context.Context, app, action string) error {
	h.did = append(h.did, action+" "+app)
	return nil
}
func (h *host) Environment() []string { return []string{"DOCKER_HOST=tcp://edge:2375"} }

func TestDo(t *testing.T) {
	edge := &host{}
	d, web, f := Doer{map[string]Docker{"edge": edge}}, rules.App{Host: "edge", Name: "web"}, rules.Facts{ID: "abc"}
	do := func(a rules.App, c watch.Check, action string) error {
		_, err := d.Do(t.Context(), a, f, c, action)
		return err
	}
	if err := do(web, watch.Check{}, "restart"); err != nil {
		t.Error(err)
	}
	if err := do(rules.App{Host: "outside", Name: "site"}, watch.Check{FixApp: web}, "restart"); err != nil {
		t.Error(err)
	}
	if err := do(rules.App{Host: "outside", Name: "site"}, watch.Check{}, "restart"); err == nil {
		t.Error("there is nothing to restart")
	}
	if got := strings.Join(edge.did, ","); got != "restart web,restart web" {
		t.Error(got)
	}
	if err := do(web, watch.Check{Script: `[ "$1 $2 $DOCKER_HOST" = "abc web tcp://edge:2375" ]`}, "script"); err != nil {
		t.Error(err)
	}
	if err := do(web, watch.Check{Script: "echo no space; exit 4"}, "script"); err == nil || !strings.Contains(err.Error(), "code 4: no space") {
		t.Error(err)
	}
}

func TestWhatAScriptPrintsIsKept(t *testing.T) {
	d := Doer{}
	for script, want := range map[string]string{"echo cleaned; echo done": "cleaned\ndone", "echo no space; exit 4": "no space"} {
		if said, _ := d.Do(t.Context(), rules.App{Name: "web"}, rules.Facts{}, watch.Check{Script: script}, "script"); said != want {
			t.Errorf("%q said %q", script, said)
		}
	}
}

func TestJudge(t *testing.T) {
	for text, want := range map[string]rules.Reading{
		"exit 0":                 {Result: rules.Good, Why: "healthy"},
		"echo queue full;exit 1": {Result: rules.Bad, Why: "queue full"},
		"exit 7":                 {Result: rules.Bad, Why: "its health script ended with code 7"},
	} {
		if got := (Doer{}).Judge(t.Context(), rules.App{}, rules.Facts{}, watch.Check{HealthScript: text}); got != want {
			t.Errorf("%s: %+v", text, got)
		}
	}
	if got := (Doer{}).Judge(t.Context(), rules.App{}, rules.Facts{}, watch.Check{}); got.Result != rules.CantTell {
		t.Errorf("a script that can't run must not cause a restart: %+v", got)
	}
}
