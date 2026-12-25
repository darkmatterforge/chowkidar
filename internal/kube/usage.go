package kube

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

const usageAge = 15 * time.Second // the cluster itself measures no more often

// usage is what every pod used at one moment, in cores and bytes, by namespace/pod.
type usage struct {
	at   time.Time
	pods map[string]amount
}

type amount struct{ cpu, memory float64 }

// nodes is how much memory each node has.
type nodes struct {
	at     time.Time
	memory map[string]float64
}

// Usage reads what every running app uses. It needs the cluster's metrics server; without
// one there is nothing to show, which is no error.
func (c *Cluster) Usage(ctx context.Context) (map[string]watch.Usage, error) {
	apps, err := c.look(ctx)
	if err != nil {
		return nil, err
	}
	pods, err := c.measure(ctx)
	if errors.Is(err, errGone) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]watch.Usage{}
	for name, a := range apps {
		if u, ok := c.sum(ctx, a, pods); ok {
			out[name] = u
		}
	}
	return out, nil
}

// Memory says how much of its limit an app uses, for the copy that uses most. One without
// a limit is measured against its node.
func (c *Cluster) Memory(ctx context.Context, f rules.Facts) (percent float64, err error) {
	pods, err := c.measure(ctx)
	if err != nil {
		return 0, err
	}
	c.mu.Lock()
	a := c.known[f.ID]
	c.mu.Unlock()
	if a == nil {
		return 0, errGone
	}
	u, ok := c.sum(ctx, a, pods)
	if !ok {
		return 0, errors.New("the cluster doesn't say how much memory it uses")
	}
	return u.Memory, nil
}

// sum adds up the processor time of an app's copies, and takes the memory of the fullest.
func (c *Cluster) sum(ctx context.Context, a *app, pods map[string]amount) (out watch.Usage, ok bool) {
	for _, p := range a.pods {
		used, measured := pods[p.Metadata.Namespace+"/"+p.Metadata.Name]
		if !measured || !p.counts() {
			continue
		}
		limit := p.limit()
		if limit == 0 {
			limit = c.room(ctx)[p.Spec.Node]
		}
		if limit == 0 {
			continue
		}
		ok = true
		out.CPU += 100 * used.cpu
		out.Memory = max(out.Memory, 100*used.memory/limit)
	}
	return out, ok
}

// limit is the memory a pod may use, or 0 when one of its containers has no limit.
func (p *pod) limit() (sum float64) {
	for _, c := range p.Spec.Containers {
		n := quantity(c.Resources.Limits["memory"])
		if n == 0 {
			return 0
		}
		sum += n
	}
	return sum
}

func (c *Cluster) measure(ctx context.Context) (map[string]amount, error) {
	c.mu.Lock()
	last := c.usage
	c.mu.Unlock()
	if time.Since(last.at) < usageAge {
		return last.pods, nil
	}
	out := map[string]amount{}
	for _, in := range c.places() {
		var list struct {
			Items []struct {
				Metadata   meta
				Containers []struct{ Usage map[string]string }
			}
		}
		if err := c.api.get(ctx, "/apis/metrics.k8s.io/v1beta1"+in+"/pods", &list); err != nil {
			return nil, err
		}
		for _, p := range list.Items {
			var sum amount
			for _, u := range p.Containers {
				sum.cpu += quantity(u.Usage["cpu"])
				sum.memory += quantity(u.Usage["memory"])
			}
			out[p.Metadata.Namespace+"/"+p.Metadata.Name] = sum
		}
	}
	c.mu.Lock()
	c.usage = usage{time.Now(), out}
	c.mu.Unlock()
	return out, nil
}

// room reads each node's memory. A token that may not see the nodes gets none, and then
// only apps with a limit are measured.
func (c *Cluster) room(ctx context.Context) map[string]float64 {
	c.mu.Lock()
	last := c.nodes
	c.mu.Unlock()
	if time.Since(last.at) < askAgain {
		return last.memory
	}
	var list struct {
		Items []struct {
			Metadata meta
			Status   struct{ Allocatable map[string]string }
		}
	}
	got := nodes{time.Now(), map[string]float64{}}
	if c.api.get(ctx, "/api/v1/nodes", &list) == nil {
		for _, n := range list.Items {
			got.memory[n.Metadata.Name] = quantity(n.Status.Allocatable["memory"])
		}
	}
	c.mu.Lock()
	c.nodes = got
	c.mu.Unlock()
	return got.memory
}

var units = []struct {
	name string
	size float64
}{
	{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"Pi", 1 << 50},
	{"n", 1e-9}, {"u", 1e-6}, {"m", 1e-3}, {"k", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"P", 1e15},
}

// quantity reads a number as Kubernetes writes it, such as 250m or 512Mi. What can't be
// read is 0.
func quantity(s string) float64 {
	size := 1.0
	for _, u := range units {
		if n, ok := strings.CutSuffix(s, u.name); ok {
			s, size = n, u.size
			break
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return n * size
}
