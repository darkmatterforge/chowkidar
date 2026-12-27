// Package kube looks at the apps of one Kubernetes cluster and starts, stops, restarts
// and updates them. An app is a Deployment, StatefulSet or DaemonSet, never a single pod,
// because pods come and go.
package kube

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

// Config says how to reach a cluster.
type Config struct {
	ID         string // how records name it
	Name       string // how people do
	Address    string // https://host:6443; empty: the cluster Chowkidar runs in
	Token      string
	CA         string // certificates and key as PEM text
	Cert       string
	Key        string
	SkipVerify bool
	Namespaces []string // empty: all of them
	TakeOver   bool     // install updates also where another tool sets the version
	SelfPod    string   // Chowkidar's own pod, whose workload it never touches
	Every      time.Duration
	Timeout    time.Duration
}

// Cluster is one Kubernetes cluster.
type Cluster struct {
	set  Config
	api  *conn
	pins map[string]string // digests to go back to, by image; only the updater uses it

	mu     sync.Mutex
	known  map[string]*app // by name and by ID, from the last look
	rights rights
	usage  usage
	nodes  nodes
}

// app is a workload with its pods.
type app struct {
	*workload
	pods []*pod
}

// New returns a cluster. It connects on first use, so an offline one is not an error.
func New(c Config) (*Cluster, error) {
	api, err := connect(c)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Name, err)
	}
	return &Cluster{set: c, api: api, pins: map[string]string{}}, nil
}

// ID returns the cluster's ID.
func (c *Cluster) ID() string { return c.set.ID }

// Pace says how often to look, and how long to wait for an answer.
func (c *Cluster) Pace() (every, timeout time.Duration) { return c.set.Every, c.set.Timeout }

// Close ends the connections that are idle.
func (c *Cluster) Close() error {
	c.api.http.CloseIdleConnections()
	return nil
}

// Environment keeps a script's docker command from reaching the Docker of the machine
// Chowkidar runs on, where a container with the same name may be something else.
func (c *Cluster) Environment() []string { return []string{"DOCKER_HOST=unix:///no-docker-here"} }

// Look reads the state of every app, except Chowkidar itself.
func (c *Cluster) Look(ctx context.Context) (map[string]watch.Seen, error) {
	apps, err := c.look(ctx)
	if err != nil {
		return nil, err
	}
	may, now := c.may(ctx), time.Now()
	out := make(map[string]watch.Seen, len(apps))
	for name, a := range apps {
		out[name] = watch.Seen{Reading: reading(a.workload, a.pods, now), Facts: facts(a.workload, may)}
	}
	return out, nil
}

func facts(w *workload, may func(kind, string) bool) rules.Facts {
	main := w.main()
	f := rules.Facts{ID: w.id(), Image: main.Image, Labels: map[string]string{}, Keeper: w.keeper()}
	for _, from := range []map[string]string{w.Spec.Template.Metadata.Labels, w.Metadata.Labels} {
		for k, v := range from {
			f.Labels[k] = v
		}
	}
	for _, e := range main.Env {
		if e.Value != "" {
			f.Env = append(f.Env, e.Name+"="+e.Value)
		}
	}
	switch {
	case !may(w.kind, w.Metadata.Namespace):
		f.Cannot = []string{rules.Restart, rules.Stop, rules.Start, rules.Update}
	case w.kind == daemonSet:
		f.Cannot = []string{rules.Stop, rules.Start} // it runs where its nodes are, not a number of times
	}
	return f
}

// look lists the workloads and gives each its pods.
func (c *Cluster) look(ctx context.Context) (map[string]*app, error) {
	var found []*workload
	byPlace := map[string][]*pod{}
	for _, in := range c.places() {
		for _, k := range kinds {
			var list struct{ Items []*workload }
			if err := c.api.get(ctx, "/apis/apps/v1"+in+"/"+string(k)+"s", &list); err != nil {
				return nil, err
			}
			for _, w := range list.Items {
				if w.kind = k; !w.plumbing() {
					found = append(found, w)
				}
			}
		}
		var list struct{ Items []*pod }
		if err := c.api.get(ctx, "/api/v1"+in+"/pods", &list); err != nil {
			return nil, err
		}
		for _, p := range list.Items {
			byPlace[p.Metadata.Namespace] = append(byPlace[p.Metadata.Namespace], p)
		}
	}
	slices.SortStableFunc(found, func(a, b *workload) int { return slices.Index(kinds, a.kind) - slices.Index(kinds, b.kind) })
	out, known := map[string]*app{}, map[string]*app{}
	for _, w := range found {
		a := &app{workload: w}
		for _, p := range byPlace[w.Metadata.Namespace] {
			if w.Spec.Selector.fits(p.Metadata.Labels) {
				a.pods = append(a.pods, p)
			}
		}
		if c.set.SelfPod != "" && slices.ContainsFunc(a.pods, func(p *pod) bool { return p.Metadata.Name == c.set.SelfPod }) {
			continue
		}
		name := w.Metadata.Namespace + "/" + w.Metadata.Name
		if out[name] != nil {
			name += " (" + string(w.kind) + ")"
		}
		out[name], known[name], known[w.id()] = a, a, a
	}
	c.mu.Lock()
	c.known = known
	c.mu.Unlock()
	return out, nil
}

// places are the parts of an address that list one namespace, or every one.
func (c *Cluster) places() (out []string) {
	for _, n := range c.set.Namespaces {
		out = append(out, "/namespaces/"+n)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// find reads one app as it is now.
func (c *Cluster) find(ctx context.Context, name string) (*app, error) {
	c.mu.Lock()
	was := c.known[name]
	c.mu.Unlock()
	if was == nil {
		if _, err := c.look(ctx); err != nil {
			return nil, err
		}
		c.mu.Lock()
		was = c.known[name]
		c.mu.Unlock()
		if was == nil {
			return nil, errGone
		}
	}
	a := &app{workload: &workload{kind: was.kind}}
	if err := c.api.get(ctx, was.path(), a.workload); err != nil {
		return nil, err
	}
	var list struct{ Items []*pod }
	if err := c.api.get(ctx, "/api/v1/namespaces/"+a.Metadata.Namespace+"/pods", &list); err != nil {
		return nil, err
	}
	for _, p := range list.Items {
		if a.Spec.Selector.fits(p.Metadata.Labels) {
			a.pods = append(a.pods, p)
		}
	}
	return a, nil
}

// Name is what a cluster is called until someone gives it a name.
func (c *Cluster) Name(context.Context) (string, error) {
	return strings.TrimSpace(c.set.Name), nil
}
