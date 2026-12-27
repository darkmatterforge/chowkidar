package kube

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
)

var now = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }

func parse[T any](t *testing.T, text string) *T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return &out
}

func TestReading(t *testing.T) {
	ready := `{"metadata":{"creationTimestamp":"` + ago(
		time.Hour,
	) + `"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}],"containerStatuses":[{"ready":true,"state":{"running":{"startedAt":"` + ago(
		time.Hour,
	) + `"}}}]}}`
	waiting := func(reason, last string) string {
		return `{"metadata":{"creationTimestamp":"` + ago(
			time.Hour,
		) + `"},"status":{"phase":"Pending","containerStatuses":[{"restartCount":7,"state":{"waiting":{"reason":"` + reason + `"}},"lastState":{` + last + `}}]}}`
	}
	running := func(age time.Duration, restarts, conditions, last string) string {
		return `{"metadata":{"creationTimestamp":"` + ago(
			time.Hour,
		) + `"},"status":{"phase":"Running","conditions":[` + conditions + `],"containerStatuses":[{"restartCount":` + restarts + `,"state":{"running":{"startedAt":"` + ago(
			age,
		) + `"}},"lastState":{` + last + `}}]}}`
	}
	const (
		crash = `"terminated":{"exitCode":1,"reason":"Error"}`
		one   = `"spec":{"replicas":1}`
		isUp  = `{"type":"Ready","status":"True"}`
	)
	for _, tc := range []struct {
		name, app string
		pods      []string
		want      rules.Result
		why       string
	}{
		{"all ready", `{"spec":{"replicas":2},"status":{"readyReplicas":2,"replicas":2,"updatedReplicas":2}}`, []string{ready, ready}, rules.Good, "2 of 2 replicas ready"},
		{"one by default", `{"spec":{},"status":{"readyReplicas":1}}`, []string{ready}, rules.Good, "1 of 1"},
		{"scaled down", `{"spec":{"replicas":0}}`, nil, rules.StoppedClean, "scaled to zero"},
		{"crash loop", `{` + one + `}`, []string{waiting("CrashLoopBackOff", crash)}, rules.Restarting, "it crashed with code 1, 7 times"},
		{"between two crashes", `{` + one + `}`, []string{`{"status":{"phase":"Running","containerStatuses":[{"restartCount":5,"state":{"terminated":{"exitCode":3}}}]}}`}, rules.Restarting, "it crashed with code 3, 6 times"},
		{"set up, and now starting", `{` + one + `}`, []string{`{"metadata":{"creationTimestamp":"` + ago(time.Second) + `"},"status":{"initContainerStatuses":[{"state":{"terminated":{"exitCode":0}}}],"containerStatuses":[{"state":{"waiting":{"reason":"PodInitializing"}}}]}}`}, rules.Starting, "0 of 1"},
		{"making room for a new one", `{` + one + `}`, []string{`{"metadata":{"deletionTimestamp":"` + ago(-20*time.Second) + `"}}`}, rules.Starting, "0 of 1"},
		{"on a node that is lost", `{` + one + `}`, []string{`{"metadata":{"deletionTimestamp":"` + ago(time.Hour) + `"}}`}, rules.Bad, "0 of 1"},
		{"just changed", `{"metadata":{"generation":3},` + one + `,"status":{"observedGeneration":2,"readyReplicas":1}}`, []string{ready}, rules.Starting, "rolling out"},
		{"out of memory", `{` + one + `}`, []string{waiting("CrashLoopBackOff", `"terminated":{"exitCode":137,"reason":"OOMKilled"}`)}, rules.Restarting, "ran out of memory"},
		{"up for a moment between crashes", `{` + one + `,"status":{"readyReplicas":1,"replicas":1,"updatedReplicas":1}}`, []string{running(5*time.Second, "4", isUp, crash)}, rules.Restarting, "crashed"},
		{"up again for good", `{` + one + `,"status":{"readyReplicas":1,"replicas":1,"updatedReplicas":1}}`, []string{running(5*time.Minute, "4", isUp, crash)}, rules.Good, "1 of 1"},
		{"no image", `{` + one + `}`, []string{waiting("ImagePullBackOff", "")}, rules.Bad, "image can't be downloaded"},
		{"no room", `{` + one + `}`, []string{`{"status":{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"0/3 nodes are available"}]}}`}, rules.Bad, "no node available, 0/3"},
		{"new", `{` + one + `}`, []string{running(20*time.Second, "0", "", "")}, rules.Starting, "0 of 1"},
		{"never ready", `{` + one + `}`, []string{running(time.Hour, "0", "", "")}, rules.Bad, "0 of 1"},
		{"slow by its own word", `{"spec":{"replicas":1,"template":{"spec":{"containers":[{"startupProbe":{"periodSeconds":10,"failureThreshold":60}}]}}}}`, []string{running(8*time.Minute, "0", "", "")}, rules.Starting, "0 of 1"},
		{"half", `{"spec":{"replicas":2},"status":{"readyReplicas":1}}`, []string{ready, running(time.Hour, "0", "", "")}, rules.Bad, "1 of 2"},
		{"not allowed more", `{` + one + `,"status":{"conditions":[{"type":"ReplicaFailure","status":"True","message":"exceeded quota"}]}}`, nil, rules.Bad, "exceeded quota"},
		{"a new version that doesn't start", `{` + one + `,"status":{"readyReplicas":1,"replicas":2,"updatedReplicas":1,"conditions":[{"type":"Progressing","status":"False","reason":"ProgressDeadlineExceeded"}]}}`, []string{ready, waiting("ErrImagePull", "")}, rules.Bad, "new version doesn't start: the image can't"},
		{"a pod on its way out", `{` + one + `,"status":{"readyReplicas":1}}`, []string{ready, `{"metadata":{"deletionTimestamp":"` + ago(0) + `"},"status":{"containerStatuses":[{"state":{"waiting":{"reason":"ErrImagePull"}}}]}}`}, rules.Good, "1 of 1"},
	} {
		w := parse[workload](t, tc.app)
		w.kind = deployment
		var pods []*pod
		for _, p := range tc.pods {
			pods = append(pods, parse[pod](t, p))
		}
		if got := reading(w, pods, now); got.Result != tc.want || !strings.Contains(got.Why, tc.why) {
			t.Errorf("%s: %+v, want %s with %q", tc.name, got, tc.want, tc.why)
		}
	}
	w := parse[workload](t, `{"status":{"desiredNumberScheduled":3,"numberReady":3}}`)
	w.kind = daemonSet
	if got := reading(w, nil, now); got.Result != rules.Good || got.Why != "3 of 3 replicas ready" {
		t.Errorf("%+v", got)
	}
}

func TestPlumbingIsLeftOut(t *testing.T) {
	if !parse[workload](t, `{"metadata":{"labels":{"svccontroller.k3s.cattle.io/svcname":"traefik"}}}`).plumbing() ||
		parse[workload](t, `{"metadata":{"labels":{"app":"web"}}}`).plumbing() {
		t.Error("only what k3s made for a load balancer is left out")
	}
}

func TestKeeperAndMain(t *testing.T) {
	for text, want := range map[string]string{
		`{"metadata":{"annotations":{"argocd.argoproj.io/tracking-id":"x"}}}`:                                                "Argo CD",
		`{"metadata":{"labels":{"kustomize.toolkit.fluxcd.io/name":"x"},"annotations":{"meta.helm.sh/release-name":"web"}}}`: "Flux",
		`{"metadata":{"annotations":{"meta.helm.sh/release-name":"web"}}}`:                                                   "Helm",
		`{"metadata":{"labels":{"app":"web"}}}`:                                                                              "",
	} {
		if got := parse[workload](t, text).keeper(); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
	const two = `"containers":[{"name":"proxy","image":"envoy"},{"name":"web","image":"nginx"}]`
	for text, want := range map[string]string{
		`{"metadata":{"name":"web"},"spec":{"template":{"spec":{` + two + `}}}}`:                                                                               "nginx",
		`{"metadata":{"name":"shop"},"spec":{"template":{"spec":{` + two + `}}}}`:                                                                              "envoy",
		`{"metadata":{"name":"shop"},"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/default-container":"web"}},"spec":{` + two + `}}}}`: "nginx",
		`{}`: "",
	} {
		if got := parse[workload](t, text).main().Image; got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

func TestSelector(t *testing.T) {
	s := parse[selector](
		t,
		`{"matchLabels":{"app":"web"},"matchExpressions":[{"key":"tier","operator":"In","values":["a","b"]},{"key":"old","operator":"DoesNotExist"}]}`,
	)
	for _, tc := range []struct {
		labels map[string]string
		want   bool
	}{
		{map[string]string{"app": "web", "tier": "b"}, true}, {map[string]string{"app": "web"}, false},
		{map[string]string{"app": "web", "tier": "a", "old": ""}, false}, {map[string]string{"app": "db", "tier": "a"}, false},
	} {
		if got := s.fits(tc.labels); got != tc.want {
			t.Errorf("%v: %v", tc.labels, got)
		}
	}
	if (selector{}).fits(nil) {
		t.Error("an empty selector must not take every pod")
	}
}

func TestQuantity(t *testing.T) {
	for text, want := range map[string]float64{"250m": 0.25, "512Mi": 512 << 20, "1500000n": 0.0015, "2": 2, "1G": 1e9, "": 0, "lots": 0} {
		if got := quantity(text); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %v, want %v", text, got, want)
		}
	}
}

func TestTagged(t *testing.T) {
	for image, want := range map[string]string{"nginx:1": "nginx:1", "nginx:1@sha256:a": "nginx:1", "host:5000/nginx@sha256:a": "host:5000/nginx@sha256:a", "nginx": "nginx"} {
		if got := tagged(image); got != want {
			t.Errorf("%s: %s, want %s", image, got, want)
		}
	}
}
