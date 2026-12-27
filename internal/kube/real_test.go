//go:build kube

package kube

import (
	"encoding/base64"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
)

const apps = `
apiVersion: v1
kind: Namespace
metadata: {name: e2e}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: e2e}
spec:
  replicas: 2
  selector: {matchLabels: {app: web}}
  template:
    metadata: {labels: {app: web}}
    spec: {containers: [{name: web, image: "registry.k8s.io/pause:3.9", resources: {limits: {memory: 32Mi}}}]}
---
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: db, namespace: e2e}
spec:
  serviceName: db
  selector: {matchLabels: {app: db}}
  template:
    metadata: {labels: {app: db}}
    spec: {containers: [{name: db, image: "registry.k8s.io/pause:3.9"}]}
---
apiVersion: apps/v1
kind: DaemonSet
metadata: {name: agent, namespace: e2e}
spec:
  selector: {matchLabels: {app: agent}}
  template:
    metadata: {labels: {app: agent}}
    spec: {containers: [{name: agent, image: "registry.k8s.io/pause:3.9"}]}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: crash, namespace: e2e}
spec:
  selector: {matchLabels: {app: crash}}
  template:
    metadata: {labels: {app: crash}}
    spec: {containers: [{name: crash, image: "busybox:1", command: [sh, -c, "exit 3"]}]}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: lost, namespace: e2e}
spec:
  selector: {matchLabels: {app: lost}}
  template:
    metadata: {labels: {app: lost}}
    spec: {containers: [{name: lost, image: "registry.k8s.io/pause:no-such-tag"}]}
`

func kubectl(t *testing.T, in string, args ...string) string {
	t.Helper()
	cmd := exec.Command("kubectl", args...)
	cmd.Stdin = strings.NewReader(in)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// as connects with one of the ready-made tokens, the way the README says.
func as(t *testing.T, name string) *Cluster {
	t.Helper()
	kubectl(t, "", "apply", "-f", "../../deploy/kubernetes/"+name+".yaml")
	field := func(f string) string {
		for range 30 {
			raw, err := base64.StdEncoding.DecodeString(
				kubectl(t, "", "-n", "chowkidar", "get", "secret", "chowkidar-"+name, "-o", "jsonpath={.data."+f+"}"),
			)
			if err == nil && len(raw) > 0 {
				return string(raw)
			}
			time.Sleep(time.Second)
		}
		t.Fatal("no token was made")
		return ""
	}
	c, err := New(
		Config{
			ID:      "k",
			Name:    "Real",
			Address: kubectl(t, "", "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}"),
			Token:   field("token"),
			CA:      field("ca\\.crt"),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The package against a real cluster: go test -tags kube ./internal/kube
func TestAgainstARealCluster(t *testing.T) {
	ctx := t.Context()
	c, looker := as(t, "act"), as(t, "look")
	kubectl(t, apps, "apply", "-f", "-")
	t.Cleanup(func() {
		if t.Failed() {
			for _, args := range []string{"get pods -o wide", "get events --sort-by=.lastTimestamp", "get statefulset,controllerrevision -o yaml"} {
				out, _ := exec.Command("kubectl", append([]string{"-n", "e2e"}, strings.Fields(args)...)...).CombinedOutput()
				t.Logf("%s:\n%s", args, out)
			}
		}
	})
	t.Cleanup(func() { _ = exec.Command("kubectl", "delete", "namespace", "e2e", "--wait=false").Run() })

	until := func(what string, f func() (string, bool)) {
		t.Helper()
		last := ""
		for range 90 {
			said, ok := f()
			if ok {
				return
			}
			last = said
			time.Sleep(2 * time.Second)
		}
		t.Fatalf("%s: still %s", what, last)
	}
	shows := func(name string, want rules.Result, why string) {
		t.Helper()
		until(name, func() (string, bool) {
			got, err := c.Look(ctx)
			if err != nil {
				t.Fatal(err)
			}
			in := got[name].Reading
			return string(in.Result) + " " + in.Why, in.Result == want && strings.Contains(in.Why, why)
		})
	}
	settled := func(name string) {
		t.Helper()
		until("settling "+name, func() (string, bool) {
			in, err := c.One(ctx, name)
			if err != nil {
				t.Fatal(err)
			}
			return string(in.Result) + " " + in.Why, in.Result == rules.Good
		})
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	shows("e2e/web", rules.Good, "2 of 2")
	shows("e2e/db", rules.Good, "1 of 1")
	shows("e2e/agent", rules.Good, "ready")
	shows("e2e/crash", rules.Restarting, "crashed with code 3")
	shows("e2e/lost", rules.Bad, "image can't be downloaded")

	for _, app := range []string{"e2e/web", "e2e/db", "e2e/agent"} {
		must(c.Act(ctx, app, rules.Restart))
		settled(app)
	}
	must(c.Act(ctx, "e2e/web", rules.Stop))
	shows("e2e/web", rules.StoppedClean, "scaled to zero")
	must(c.Act(ctx, "e2e/web", rules.Start))
	settled("e2e/web")

	for _, app := range []string{"e2e/web", "e2e/db", "e2e/agent"} {
		was, err := c.Image(ctx, app)
		must(err)
		if was.Name != "registry.k8s.io/pause:3.9" || !strings.HasPrefix(was.ID, "sha256:") || was.Fixed {
			t.Fatalf("%s: %+v", app, was)
		}
		must(c.Replace(ctx, app, "registry.k8s.io/pause:3.10", false))
		settled(app)
		must(c.Keep(ctx, app))
		now, err := c.Image(ctx, app)
		must(err)
		if now.Name != "registry.k8s.io/pause:3.10" || slices.Contains(now.Digests, was.ID) {
			t.Fatalf("%s: %+v after %+v", app, now, was)
		}

		// A version that doesn't exist goes back, also where Kubernetes would get stuck.
		must(c.Replace(ctx, app, "registry.k8s.io/pause:no-such-tag", false))
		until("noticing the bad image of "+app, func() (string, bool) {
			in, err := c.One(ctx, app)
			must(err)
			return string(in.Result) + " " + in.Why, in.Result == rules.Bad
		})
		must(c.Undo(ctx, app))
		settled(app)
	}

	until("measuring", func() (string, bool) {
		got, err := c.Usage(ctx)
		must(err)
		return "nothing", got["e2e/web"].Memory > 0
	})

	got, err := looker.Look(ctx)
	must(err)
	if len(got["e2e/web"].Cannot) != 4 {
		t.Errorf("a token that only looks: %+v", got["e2e/web"])
	}
	if err := looker.Act(ctx, "e2e/web", rules.Restart); err == nil || !strings.Contains(err.Error(), "isn't allowed") {
		t.Errorf("a token that only looks: %v", err)
	}
	for _, name := range []string{"act", "look"} {
		out, _ := exec.Command("kubectl", "auth", "can-i", "get", "secrets", "--as", "system:serviceaccount:chowkidar:chowkidar-"+name).
			CombinedOutput()
		if !strings.HasPrefix(string(out), "no") {
			t.Errorf("%s must not read secrets: %s", name, out)
		}
	}
}
