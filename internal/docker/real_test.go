//go:build docker

package docker

import (
	"bytes"
	"context"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/store"
	"chowkidar/internal/watch"
)

// dockerOnly does what Docker can do, and has no health scripts.
type dockerOnly struct{ h *Host }

func (d dockerOnly) Do(ctx context.Context, a rules.App, _ rules.Facts, _ watch.Check, action string) (string, error) {
	return "", d.h.Act(ctx, a.Name, action)
}

func (dockerOnly) Judge(context.Context, rules.App, rules.Facts, watch.Check) rules.Reading {
	return rules.Reading{Result: rules.Good}
}

// The rules against a real Docker: go test -tags docker ./internal/docker
func TestAgainstRealDocker(t *testing.T) {
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	health := []string{"--health-interval=1s", "--health-retries=1", "--health-timeout=1s"}
	apps := map[string][]string{
		"fixable": append(health, "--health-cmd=test $(cat /n) -gt 1", "busybox", "sh", "-c", "echo x >>/c; wc -l </c >/n; exec sleep 999"),
		"broken":  append(health, "--health-cmd=false", "busybox", "sleep", "999"),
		"looping": {"--restart=always", "busybox", "false"},
		"crashed": {"busybox", "sh", "-c", "exit 3"},
		"stopped": {"--stop-timeout=1", "busybox", "sleep", "999"},
		"held":    append(health, "--health-cmd=false", "busybox", "sleep", "999"),
	}
	for name, args := range apps {
		full := "ck-" + name
		_ = exec.Command("docker", "rm", "-f", full).Run()
		run(append([]string{"run", "-d", "--name", full}, args...)...)
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", full).Run() })
	}
	run("stop", "ck-stopped")

	h, err := New(Config{ID: "here", Name: "here", Address: "/var/run/docker.sock", Every: time.Second, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	p := rules.Defaults()
	p.BadChecks, p.GoodChecks, p.Wait, p.StuckAfter = 2, 2, 4*time.Second, 6*time.Second
	setup := watch.Setup{
		Checks: []watch.Check{{
			Check: rules.Check{ID: "t", Name: "Test", Match: func(a rules.App, _ rules.Facts) rules.Fit {
				if strings.HasPrefix(a.Name, "ck-") {
					return rules.Covers
				}
				return rules.No
			}},
			Policy: p, Every: time.Second, Timeout: 20 * time.Second,
		}},
		PausedApps: []rules.App{{Host: "here", Name: "ck-held"}},
	}
	var log bytes.Buffer
	w := watch.New(
		file,
		dockerOnly{h},
		func() watch.Setup { return setup },
		slog.New(slog.NewTextHandler(&log, nil)),
		func(store.Entry, string) {},
		2,
		h,
	)
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	w.Run(ctx)
	t.Log("\n" + log.String())

	got, err := file.Records(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]struct {
		state rules.State
		tries int
	}{
		"fixable": {rules.Healthy, 1}, "broken": {rules.NeedsYou, 3}, "looping": {rules.NeedsYou, 0},
		"crashed": {rules.NeedsYou, 3}, "stopped": {rules.Stopped, 0}, "held": {rules.Paused, 0},
	} {
		if r := got[rules.App{Host: "here", Name: "ck-" + name}]; r.State != want.state || r.Tries != want.tries {
			t.Errorf("%s: %+v, want %+v", name, r, want)
		}
	}
}
