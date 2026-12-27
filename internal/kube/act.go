package kube

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"chowkidar/internal/rules"
)

const (
	copiesMark  = "chowkidar/copies"                  // how many ran before a stop
	restartMark = "kubectl.kubernetes.io/restartedAt" // the same one kubectl uses
	noticeLimit = 15 * time.Second                    // for the cluster to take in a change
)

// Act runs one action on an app.
func (c *Cluster) Act(ctx context.Context, name, action string) error {
	a, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	switch action {
	case rules.Restart:
		if a.want() == 0 {
			return c.start(ctx, a)
		}
		if err := c.api.patch(ctx, a.path(), template(map[string]any{"metadata": restarted()}, nil)); err != nil {
			return err
		}
		return c.unstick(ctx, a)
	case rules.Start:
		return c.start(ctx, a)
	case rules.Stop:
		return c.stop(ctx, a)
	}
	return fmt.Errorf("%q is not something Kubernetes can do", action)
}

// template is a change to the pods of a workload, and to its own annotations.
func template(pods, marks map[string]any) map[string]any {
	return map[string]any{"metadata": map[string]any{"annotations": marks}, "spec": map[string]any{"template": pods}}
}

func restarted() map[string]any {
	return map[string]any{"annotations": map[string]any{restartMark: time.Now().Format(time.RFC3339)}}
}

// stop takes away every copy, and notes how many there were.
func (c *Cluster) stop(ctx context.Context, a *app) error {
	switch {
	case a.kind == daemonSet:
		return errors.New("a DaemonSet runs on every node, so it can't be stopped")
	case a.want() == 0:
		return nil
	}
	return c.scale(ctx, a, 0, strconv.Itoa(a.want()))
}

func (c *Cluster) start(ctx context.Context, a *app) error {
	if a.kind == daemonSet || a.want() > 0 {
		return nil
	}
	n, err := strconv.Atoi(a.Metadata.Annotations[copiesMark])
	if err != nil || n < 1 {
		n = 1
	}
	return c.scale(ctx, a, n, nil)
}

func (c *Cluster) scale(ctx context.Context, a *app, copies int, mark any) error {
	return c.api.patch(
		ctx,
		a.path(),
		map[string]any{
			"metadata": map[string]any{"annotations": map[string]any{copiesMark: mark}},
			"spec":     map[string]any{"replicas": copies},
		},
	)
}

// unstick removes the broken copies of a StatefulSet that are from before a change.
// Kubernetes waits for a broken copy to become healthy before it replaces it, which would
// be forever. The other kinds replace theirs without help.
func (c *Cluster) unstick(ctx context.Context, a *app) error {
	if a.kind != statefulSet {
		return nil
	}
	if err := c.noticed(ctx, a); err != nil {
		return err
	}
	// Read again, because an old copy may have been made just before the change was noticed.
	a, err := c.find(ctx, a.id())
	if err != nil {
		return err
	}
	for _, p := range a.pods {
		if !p.counts() || p.ready() || p.Metadata.Labels["controller-revision-hash"] == a.Status.Revision {
			continue
		}
		err := c.api.ask(ctx, http.MethodDelete, "/api/v1/namespaces/"+p.Metadata.Namespace+"/pods/"+p.Metadata.Name, "", nil, nil)
		if err != nil && !errors.Is(err, errGone) {
			return fmt.Errorf("its copy %s is stuck and couldn't be replaced: %w", p.Metadata.Name, err)
		}
	}
	return nil
}

// noticed waits until the cluster has taken in the latest change. A copy that is removed
// before that comes back as it was.
func (c *Cluster) noticed(ctx context.Context, a *app) error {
	ctx, cancel := context.WithTimeout(ctx, noticeLimit)
	defer cancel()
	for {
		now := workload{}
		if err := c.api.get(ctx, a.path(), &now); err != nil {
			return err
		}
		if now.Metadata.Generation > a.Metadata.Generation && now.Status.Observed >= now.Metadata.Generation {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("the cluster didn't take in the change in time")
		case <-time.After(300 * time.Millisecond):
		}
	}
}
