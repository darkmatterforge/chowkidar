package kube

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

// beforeMark holds what an update replaced, so that going back also works after
// Chowkidar itself was restarted.
const beforeMark = "chowkidar/before"

// before is what a workload ran until an update.
type before struct {
	Image  string `json:"image"`
	Digest string `json:"digest"`
	To     string `json:"to"`
}

// Patience is how long an update may take here. The nodes fetch the image as part of
// it, and the copies are replaced one after another.
func (c *Cluster) Patience() time.Duration { return 15 * time.Minute }

// Image reads what an app runs.
func (c *Cluster) Image(ctx context.Context, name string) (watch.Running, error) {
	a, err := c.find(ctx, name)
	if err != nil {
		return watch.Running{}, err
	}
	main := a.main()
	out := watch.Running{Name: tagged(main.Image), Fixed: !c.may(ctx)(a.kind, a.Metadata.Namespace) || main.Pull == "Never"}
	if !c.set.TakeOver {
		out.Keeper = a.keeper()
	}
	for _, p := range a.pods {
		for _, s := range p.Status.Containers {
			if d := s.digest(); s.Name == main.Name && p.counts() && d != "" && !slices.Contains(out.Digests, d) {
				out.Digests = append(out.Digests, d)
			}
		}
	}
	if len(out.Digests) == 0 {
		return out, errors.New("none of its copies run, so its image isn't known")
	}
	out.ID = out.Digests[0]
	return out, nil
}

// tagged leaves out the digest behind a tag, because the tag says what to look for.
func tagged(image string) string {
	name, _, pinned := strings.Cut(image, "@")
	if pinned && strings.Contains(name[strings.LastIndex(name, "/")+1:], ":") {
		return name
	}
	return image
}

// Pull does nothing: each node fetches the image itself, with the cluster's own logins.
func (c *Cluster) Pull(context.Context, string, string, string) error { return nil }

// Tag remembers which build of an image is meant by the next Replace.
func (c *Cluster) Tag(_ context.Context, digest, image string) error {
	c.pins[image] = digest
	return nil
}

// Replace gives an app another image. Kubernetes keeps the old copies until the new ones
// are ready. The data in its volumes can't be copied from here, so copyData is ignored.
func (c *Cluster) Replace(ctx context.Context, name, image string, _ bool) error {
	a, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	if a.Spec.Update.Type == "OnDelete" {
		return errors.New("it only changes when its pods are deleted by hand, as its update strategy is OnDelete")
	}
	was, main := before{Image: a.main().Image, To: image}, a.main().Name
	for _, p := range a.pods {
		for _, s := range p.Status.Containers {
			if s.Name == main && was.Digest == "" {
				was.Digest = s.digest()
			}
		}
	}
	mark, err := json.Marshal(was)
	if err != nil {
		return err
	}
	pull := "" // the same tag means something else now, so every node must ask again
	if image == tagged(was.Image) {
		pull = "Always"
	}
	if pin := c.pins[image]; pin != "" {
		image, pull = image+"@"+pin, ""
		delete(c.pins, tagged(image))
	}
	if err := c.run(ctx, a, image, pull, string(mark)); err != nil {
		return err
	}
	return c.unstick(ctx, a)
}

// run sets the image, and restarts the app also when its name stays the same.
func (c *Cluster) run(ctx context.Context, a *app, image, pull string, mark any) error {
	set := map[string]any{"name": a.main().Name, "image": image}
	if pull != "" {
		set["imagePullPolicy"] = pull
	}
	return c.api.patch(
		ctx,
		a.path(),
		template(
			map[string]any{"metadata": restarted(), "spec": map[string]any{"containers": []any{set}}},
			map[string]any{beforeMark: mark},
		),
	)
}

// Keep forgets what an update replaced.
func (c *Cluster) Keep(ctx context.Context, name string) error {
	a, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	return c.api.patch(ctx, a.path(), map[string]any{"metadata": map[string]any{"annotations": map[string]any{beforeMark: nil}}})
}

// Undo puts back what an update replaced. When the tag stayed the same, the old build is
// asked for by its digest.
func (c *Cluster) Undo(ctx context.Context, name string) error {
	a, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	mark := a.Metadata.Annotations[beforeMark]
	if mark == "" {
		return nil // it never got as far as changing anything
	}
	var was before
	if err := json.Unmarshal([]byte(mark), &was); err != nil {
		return err
	}
	image := was.Image
	if tagged(image) == was.To && was.Digest != "" {
		image = was.To + "@" + was.Digest
	}
	if err := c.run(ctx, a, image, "", nil); err != nil {
		return err
	}
	return c.unstick(ctx, a)
}

// One reads how an app is during an update: good only once every copy runs the new
// version.
func (c *Cluster) One(ctx context.Context, name string) (rules.Reading, error) {
	a, err := c.find(ctx, name)
	if err != nil {
		return rules.Reading{}, err
	}
	in := reading(a.workload, a.pods, time.Now())
	if in.Result == rules.Good && !a.rolledOut() {
		if t := a.newest(); t != nil {
			return rules.Reading{Result: rules.Bad, Why: t.why}, nil
		}
		in.Result = rules.Starting
	}
	return in, nil
}

// newest is what keeps a new copy from starting while the old ones still run.
func (a *app) newest() *trouble {
	for _, p := range a.pods {
		if p.counts() && !p.ready() {
			if t := p.trouble(time.Now()); t != nil {
				return t
			}
		}
	}
	return nil
}

// Clean does nothing: the nodes remove old images by themselves.
func (c *Cluster) Clean(context.Context, time.Time, []string) error { return nil }
