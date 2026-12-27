package kube

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"chowkidar/internal/rules"
)

// cluster is a stand-in for a cluster's API that keeps one Deployment, one StatefulSet
// and one DaemonSet, takes patches, and rolls each one out at once.
type cluster struct {
	mu      sync.Mutex
	objects map[string]map[string]any // by path
	pods    []string
	may     bool
	metrics bool
	asked   []string // everything but reads
}

const root = "/apis/apps/v1/namespaces/media/"

func object(kind, name, image string, extra string) map[string]any {
	var out map[string]any
	text := `{"metadata":{"name":"` + name + `","namespace":"media","generation":1,"labels":{"app":"` + name + `"},"annotations":{}},
		"spec":{"replicas":2,"selector":{"matchLabels":{"app":"` + name + `"}},"template":{"metadata":{"labels":{"app":"` + name + `"},"annotations":{}},"spec":{"containers":[{"name":"` + name + `","image":"` + image + `","env":[{"name":"MODE","value":"fast"}]}]}}},
		"status":{"observedGeneration":1,"replicas":2,"readyReplicas":2,"updatedReplicas":2,"desiredNumberScheduled":0,"updateRevision":"new"}` + extra + `}`
	if kind == "daemonsets" {
		text = strings.Replace(
			strings.Replace(text, `"replicas":2,"selector"`, `"selector"`, 1),
			`"replicas":2,"readyReplicas":2,"updatedReplicas":2,"desiredNumberScheduled":0`,
			`"desiredNumberScheduled":3,"numberReady":3,"updatedNumberScheduled":3`,
			1,
		)
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		panic(err)
	}
	return out
}

func podOf(app, n, image string, up bool) string {
	return fmt.Sprintf(
		`{"metadata":{"name":"%s-%s","namespace":"media","labels":{"app":"%s"},"creationTimestamp":"2020-01-01T00:00:00Z"},"spec":{"nodeName":"n1","containers":[{"name":"%s","resources":{"limits":{"memory":"100Mi"}}}]},
		"status":{"phase":"Running","conditions":[{"type":"Ready","status":"%s"}],"containerStatuses":[{"name":"%s","imageID":"docker.io/library/%s@sha256:old","state":{"running":{"startedAt":"2020-01-01T00:00:00Z"}}}]}}`,
		app,
		n,
		app,
		app,
		map[bool]string{true: "True", false: "False"}[up],
		app,
		image,
	)
}

// merge does what a strategic merge patch does, for the fields used here.
func merge(into, patch map[string]any) {
	for k, v := range patch {
		switch v := v.(type) {
		case nil:
			delete(into, k)
		case map[string]any:
			if _, ok := into[k].(map[string]any); !ok {
				into[k] = map[string]any{}
			}
			merge(into[k].(map[string]any), v)
		case []any: // containers, by name
			for _, item := range v {
				for _, was := range into[k].([]any) {
					if was.(map[string]any)["name"] == item.(map[string]any)["name"] {
						merge(was.(map[string]any), item.(map[string]any))
					}
				}
			}
		default:
			into[k] = v
		}
	}
}

func (c *cluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer good" {
		http.Error(w, `{"message":"Unauthorized"}`, http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	path := strings.Replace(r.URL.Path, "/apis/apps/v1/d", root+"d", 1)
	path = strings.Replace(path, "/apis/apps/v1/s", root+"s", 1)
	switch {
	case strings.HasSuffix(path, "selfsubjectaccessreviews"):
		_, _ = fmt.Fprintf(w, `{"status":{"allowed":%v}}`, c.may)
	case strings.HasPrefix(path, "/apis/metrics"):
		if !c.metrics {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(
			w,
			`{"items":[{"metadata":{"name":"plex-1","namespace":"media"},"containers":[{"usage":{"cpu":"250m","memory":"80Mi"}}]},{"metadata":{"name":"plex-2","namespace":"media"},"containers":[{"usage":{"cpu":"50m","memory":"20Mi"}}]}]}`,
		)
	case r.Method == http.MethodDelete:
		c.asked = append(c.asked, "delete "+path)
	case strings.HasSuffix(path, "/pods"):
		_, _ = fmt.Fprintf(w, `{"items":[%s]}`, strings.Join(c.pods, ","))
	case r.Method == http.MethodPatch:
		var patch map[string]any
		_ = json.Unmarshal(body, &patch)
		o := c.objects[path]
		merge(o, patch)
		meta := o["metadata"].(map[string]any)
		meta["generation"] = asInt(meta["generation"]) + 1
		o["status"].(map[string]any)["observedGeneration"] = meta["generation"]
		c.asked = append(c.asked, "patch "+strings.TrimPrefix(path, root))
	case c.objects[path] != nil:
		_ = json.NewEncoder(w).Encode(c.objects[path])
	default:
		var items []any
		for at, o := range c.objects {
			if strings.HasPrefix(at, path+"/") {
				items = append(items, o)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}

func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

func newCluster(t *testing.T, change func(*Config)) (*cluster, *Cluster) {
	t.Helper()
	c := &cluster{may: true, objects: map[string]map[string]any{
		root + "deployments/plex": object("deployments", "plex", "plex:1", ""),
		root + "statefulsets/db":  object("statefulsets", "db", "postgres:17", ""),
		root + "daemonsets/plex":  object("daemonsets", "plex", "agent:1", ""),
	}, pods: []string{podOf("plex", "1", "plex", true), podOf("plex", "2", "plex", true), podOf("db", "0", "postgres", true)}}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	set := Config{ID: "k", Name: "Cluster", Address: srv.URL, Token: "good"}
	if change != nil {
		change(&set)
	}
	k, err := New(set)
	if err != nil {
		t.Fatal(err)
	}
	return c, k
}

func (c *cluster) read(path string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, _ := json.Marshal(c.objects[root+path])
	return string(raw)
}

func TestLook(t *testing.T) {
	_, k := newCluster(t, nil)
	got, err := k.Look(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	plex := got["media/plex"]
	if len(got) != 3 || plex.Result != rules.Good || plex.Image != "plex:1" || plex.Labels["app"] != "plex" ||
		!slices.Equal(plex.Env, []string{"MODE=fast"}) ||
		plex.ID != "media/deployment/plex" ||
		len(plex.Cannot) != 0 {
		t.Errorf("%+v", got)
	}
	if agent := got["media/plex (daemonset)"]; agent.Image != "agent:1" || !slices.Equal(agent.Cannot, []string{"stop", "start"}) {
		t.Errorf("one with the same name must be told apart: %+v", got)
	}
}

func TestChowkidarLeavesItselfAlone(t *testing.T) {
	_, k := newCluster(t, func(c *Config) { c.SelfPod = "db-0" })
	if got, err := k.Look(t.Context()); err != nil || len(got) != 2 {
		t.Errorf("%v %v", got, err)
	}
}

func TestATokenThatOnlyLooks(t *testing.T) {
	c, k := newCluster(t, nil)
	c.may = false
	got, err := k.Look(t.Context())
	if err != nil || len(got["media/plex"].Cannot) != 4 {
		t.Errorf("%+v %v", got["media/plex"], err)
	}
	if run, err := k.Image(t.Context(), "media/plex"); err != nil || !run.Fixed {
		t.Errorf("%+v %v", run, err)
	}
	_, k = newCluster(t, func(c *Config) { c.Token = "bad" })
	if _, err := k.Look(t.Context()); err == nil || !strings.Contains(err.Error(), "doesn't accept this token") {
		t.Error(err)
	}
}

func TestActions(t *testing.T) {
	c, k := newCluster(t, nil)
	do := func(app, action string) {
		t.Helper()
		if err := k.Act(t.Context(), app, action); err != nil {
			t.Fatalf("%s %s: %v", action, app, err)
		}
	}
	do("media/plex", "restart")
	if !strings.Contains(c.read("deployments/plex"), restartMark) {
		t.Error(c.read("deployments/plex"))
	}
	do("media/plex", "stop")
	if o := c.read("deployments/plex"); !strings.Contains(o, `"replicas":0`) || !strings.Contains(o, `"chowkidar/copies":"2"`) {
		t.Error("a stop must remember how many ran", o)
	}
	do("media/plex", "start")
	if o := c.read("deployments/plex"); !strings.Contains(o, `"replicas":2,"selector"`) || strings.Contains(o, "chowkidar/copies") {
		t.Error("a start must bring all of them back", o)
	}
	if err := k.Act(t.Context(), "media/plex (daemonset)", "stop"); err == nil {
		t.Error("a DaemonSet can't be stopped")
	}
	if err := k.Act(t.Context(), "media/gone", "restart"); err == nil {
		t.Error("an app that isn't there can't be restarted")
	}
}

func TestAStuckStatefulSetIsFreed(t *testing.T) {
	c, k := newCluster(t, nil)
	c.pods = append(
		c.pods,
		podOf("db", "1", "postgres", false),
		strings.Replace(podOf("db", "2", "postgres", false), `"app":"db"`, `"app":"db","controller-revision-hash":"new"`, 1),
	)
	if err := k.Act(t.Context(), "media/db", "restart"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"patch statefulsets/db", "delete /api/v1/namespaces/media/pods/db-1"}; !slices.Equal(c.asked, want) {
		t.Errorf("only the broken copy from before goes: %v", c.asked)
	}
}

func TestUpdateAndBack(t *testing.T) {
	ctx := t.Context()
	c, k := newCluster(t, nil)
	run, err := k.Image(ctx, "media/plex")
	if err != nil || run.Name != "plex:1" || run.ID != "sha256:old" || run.Fixed || run.Keeper != "" {
		t.Fatalf("%+v %v", run, err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(k.Replace(ctx, "media/plex", "plex:2", false))
	if o := c.read("deployments/plex"); !strings.Contains(o, `"image":"plex:2"`) || strings.Contains(o, "imagePullPolicy") {
		t.Error(o)
	}
	if in, err := k.One(ctx, "media/plex"); err != nil || in.Result != rules.Good {
		t.Errorf("%+v %v", in, err)
	}
	must(k.Undo(ctx, "media/plex"))
	if o := c.read("deployments/plex"); !strings.Contains(o, `"image":"plex:1"`) || strings.Contains(o, beforeMark) {
		t.Error(o)
	}

	// The same tag with something else behind it is fetched again, and undone by digest.
	must(k.Replace(ctx, "media/plex", "plex:1", false))
	if o := c.read("deployments/plex"); !strings.Contains(o, `"imagePullPolicy":"Always"`) {
		t.Error(o)
	}
	must(k.Undo(ctx, "media/plex"))
	if o := c.read("deployments/plex"); !strings.Contains(o, `"image":"plex:1@sha256:old"`) {
		t.Error(o)
	}
	must(k.Undo(ctx, "media/plex")) // nothing left to undo

	must(k.Tag(ctx, "sha256:older", "plex:1"))
	must(k.Replace(ctx, "media/plex", "plex:1", false))
	must(k.Keep(ctx, "media/plex"))
	if o := c.read("deployments/plex"); !strings.Contains(o, `"image":"plex:1@sha256:older"`) || strings.Contains(o, beforeMark) {
		t.Error(o)
	}
}

func TestAnotherToolSetsTheVersion(t *testing.T) {
	for _, over := range []bool{false, true} {
		c, k := newCluster(t, func(c *Config) { c.TakeOver = over })
		c.objects[root+"deployments/plex"]["metadata"].(map[string]any)["annotations"].(map[string]any)["meta.helm.sh/release-name"] = "plex"
		run, err := k.Image(t.Context(), "media/plex")
		if err != nil || (run.Keeper == "Helm") == over {
			t.Errorf("take over %v: %+v %v", over, run, err)
		}
	}
}

func TestHalfRolledOutIsNotGood(t *testing.T) {
	c, k := newCluster(t, nil)
	c.objects[root+"deployments/plex"]["status"].(map[string]any)["updatedReplicas"] = 1
	if in, err := k.One(t.Context(), "media/plex"); err != nil || in.Result != rules.Starting {
		t.Errorf("%+v %v", in, err)
	}
	c.pods = append(
		c.pods,
		strings.Replace(
			podOf("plex", "3", "plex", false),
			`"state":{"running":{"startedAt":"2020-01-01T00:00:00Z"}}`,
			`"state":{"waiting":{"reason":"ErrImagePull"}}`,
			1,
		),
	)
	if in, _ := k.One(t.Context(), "media/plex"); in.Result != rules.Bad {
		t.Errorf("a new copy that can't start is bad, though the old ones run: %+v", in)
	}
}

func TestUsage(t *testing.T) {
	c, k := newCluster(t, nil)
	if got, err := k.Usage(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("a cluster without a metrics server is no error: %v %v", got, err)
	}
	c.metrics = true
	got, err := k.Usage(t.Context())
	if u := got["media/plex"]; err != nil || u.CPU != 30 || u.Memory != 80 {
		t.Errorf("%+v %v", got, err)
	}
	if m, err := k.Memory(t.Context(), rules.Facts{ID: "media/deployment/plex"}); err != nil || m != 80 {
		t.Errorf("%v %v", m, err)
	}
}
