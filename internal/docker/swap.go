package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"chowkidar/internal/rules"
	"chowkidar/internal/watch"
)

// The names an update gives to what it sets aside.
const (
	asideSuffix = "-before-update"
	copyPrefix  = "chowkidar-copy-"
	helperLabel = "com.chowkidar.helper"
)

// Image reads what an app runs.
func (h *Host) Image(ctx context.Context, app string) (watch.Running, error) {
	c, err := h.api.ContainerInspect(ctx, app, client.ContainerInspectOptions{})
	if err != nil {
		return watch.Running{}, err
	}
	out := watch.Running{Name: c.Container.Config.Image, ID: c.Container.Image}
	img, err := h.api.ImageInspect(ctx, out.ID)
	if err != nil {
		return out, nil // an image removed by hand; the app still runs
	}
	for _, d := range img.RepoDigests {
		_, digest, _ := strings.Cut(d, "@")
		out.Digests = append(out.Digests, digest)
	}
	return out, nil
}

// Pull fetches an image. User and password may be empty.
func (h *Host) Pull(ctx context.Context, image, user, password string) error {
	var o client.ImagePullOptions
	if user+password != "" {
		raw, err := json.Marshal(map[string]string{"username": user, "password": password})
		if err != nil {
			return err
		}
		o.RegistryAuth = base64.URLEncoding.EncodeToString(raw)
	}
	res, err := h.api.ImagePull(ctx, image, o)
	if err != nil {
		return err
	}
	err = res.Wait(ctx)
	return errors.Join(err, res.Close())
}

// Replace runs an app from another image, with everything else as it was. The old
// container is set aside, not removed: finish with Keep or Undo. With copyData, the
// app's data is copied first, so that Undo can put that back too.
func (h *Host) Replace(ctx context.Context, app, image string, copyData bool) error {
	res, err := h.api.ContainerInspect(ctx, app, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	old := res.Container
	if err := h.replaceable(ctx, old); err != nil {
		return err
	}
	create, err := h.recipe(ctx, old, image)
	if err != nil {
		return err
	}
	create.Name = app
	if copyData {
		if err := h.help(ctx, old.Image, "command -v find && command -v cp && command -v rm", nil); err != nil {
			return errors.New("its image has no tools to copy its data with, so it can't be updated safely from here. Nothing was stopped")
		}
	}
	if _, err := h.api.ContainerStop(ctx, old.ID, client.ContainerStopOptions{}); err != nil {
		return err
	}
	if copyData {
		if err := h.copyData(ctx, old, false); err != nil {
			_, again := h.api.ContainerStart(ctx, old.ID, client.ContainerStartOptions{})
			return errors.Join(fmt.Errorf("its data couldn't be copied, so nothing was changed: %w", err), again)
		}
	}
	if _, err := h.api.ContainerRename(ctx, old.ID, client.ContainerRenameOptions{NewName: app + asideSuffix}); err != nil {
		_, again := h.api.ContainerStart(ctx, old.ID, client.ContainerStartOptions{})
		return errors.Join(err, again)
	}
	made, err := h.api.ContainerCreate(ctx, create)
	if err == nil {
		_, err = h.api.ContainerStart(ctx, made.ID, client.ContainerStartOptions{})
	}
	if err != nil {
		return errors.Join(err, h.Undo(context.WithoutCancel(ctx), app))
	}
	return nil
}

// replaceable refuses apps that would break, or take others with them.
func (h *Host) replaceable(ctx context.Context, old container.InspectResponse) error {
	if old.HostConfig.AutoRemove {
		return errors.New("it removes itself when it stops, so it can't be put back")
	}
	if h.selfID != "" && strings.HasPrefix(old.ID, h.selfID) {
		return errors.New("this is Chowkidar itself, which can't replace itself while it runs")
	}
	list, err := h.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return err
	}
	for _, c := range list.Items {
		if c.HostConfig.NetworkMode == "container:"+old.ID {
			return fmt.Errorf("%s uses its network, so update them together by hand", strings.TrimPrefix(c.Names[0], "/"))
		}
	}
	return nil
}

// recipe is how to make the container again from another image. What came from the old
// image and not from a person is left out, so the new image's own values apply.
func (h *Host) recipe(ctx context.Context, old container.InspectResponse, image string) (client.ContainerCreateOptions, error) {
	cfg, host := *old.Config, *old.HostConfig
	cfg.Image = image
	if strings.HasPrefix(old.ID, cfg.Hostname) {
		cfg.Hostname = "" // Docker's own choice
	}
	if img, err := h.api.ImageInspect(ctx, old.Image); err == nil && img.Config != nil {
		was := img.Config
		cfg.Env = slices.DeleteFunc(slices.Clone(cfg.Env), func(e string) bool { return slices.Contains(was.Env, e) })
		if slices.Equal(cfg.Entrypoint, was.Entrypoint) {
			cfg.Entrypoint = nil
			if slices.Equal(cfg.Cmd, was.Cmd) {
				cfg.Cmd = nil
			}
		}
		cfg.Labels = maps.Clone(cfg.Labels)
		maps.DeleteFunc(cfg.Labels, func(k, v string) bool { return was.Labels[k] == v })
		if cfg.WorkingDir == was.WorkingDir {
			cfg.WorkingDir = ""
		}
		if cfg.User == was.User {
			cfg.User = ""
		}
		if cfg.StopSignal == was.StopSignal {
			cfg.StopSignal = ""
		}
		if sameJSON(cfg.Healthcheck, was.Healthcheck) {
			cfg.Healthcheck = nil
		}
		cfg.Volumes = nil // kept by name below
	}
	host.Binds = slices.Clone(host.Binds)
	for _, m := range old.Mounts {
		if m.Type == mount.TypeVolume && !mentioned(host, m.Destination) {
			host.Binds = append(host.Binds, m.Name+":"+m.Destination) // a nameless volume, whose data must not be lost
		}
	}
	nets := map[string]*network.EndpointSettings{}
	if old.NetworkSettings != nil && !host.NetworkMode.IsContainer() && !host.NetworkMode.IsHost() {
		for n, e := range old.NetworkSettings.Networks {
			nets[n] = &network.EndpointSettings{
				IPAMConfig: e.IPAMConfig, Links: e.Links, DriverOpts: e.DriverOpts, GwPriority: e.GwPriority,
				Aliases: slices.DeleteFunc(slices.Clone(e.Aliases), func(a string) bool { return strings.HasPrefix(old.ID, a) }),
			}
		}
	}
	return client.ContainerCreateOptions{
		Config:           &cfg,
		HostConfig:       &host,
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: nets},
	}, nil
}

func mentioned(h container.HostConfig, dest string) bool {
	return slices.ContainsFunc(
		h.Binds,
		func(b string) bool { parts := strings.Split(b, ":"); return len(parts) > 1 && parts[1] == dest },
	) ||
		slices.ContainsFunc(h.Mounts, func(m mount.Mount) bool { return m.Target == dest })
}

func sameJSON(a, b any) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && string(x) == string(y)
}

// Keep ends an update that worked: the old container goes. Its volumes stay.
func (h *Host) Keep(ctx context.Context, app string) error {
	_, gone, err := h.inspect(ctx, app+asideSuffix)
	if err != nil || gone {
		return err
	}
	_, err = h.api.ContainerRemove(ctx, app+asideSuffix, client.ContainerRemoveOptions{Force: true})
	return err
}

// Undo ends an update that didn't work: the old container comes back, and its data too
// when it was copied. It is safe to call at any point of an update, more than once.
func (h *Host) Undo(ctx context.Context, app string) error {
	old, gone, err := h.inspect(ctx, app+asideSuffix)
	if err != nil {
		return err
	}
	if gone { // it was never set aside, only stopped
		_, err := h.api.ContainerStart(ctx, app, client.ContainerStartOptions{})
		return err
	}
	if _, gone, err := h.inspect(ctx, app); err != nil {
		return err
	} else if !gone {
		if _, err := h.api.ContainerRemove(ctx, app, client.ContainerRemoveOptions{Force: true}); err != nil {
			return err
		}
	}
	if err := h.copyData(ctx, old, true); err != nil {
		return fmt.Errorf("its data couldn't be put back; the copy is safe: %w", err)
	}
	if _, err := h.api.ContainerRename(ctx, old.ID, client.ContainerRenameOptions{NewName: app}); err != nil {
		return err
	}
	_, err = h.api.ContainerStart(ctx, old.ID, client.ContainerStartOptions{})
	return err
}

// copyData copies everything the app can write into volumes of ours, or back. The work
// is done by the app's own image, so nothing else has to be fetched.
func (h *Host) copyData(ctx context.Context, old container.InspectResponse, back bool) error {
	name := strings.TrimSuffix(strings.TrimPrefix(old.Name, "/"), asideSuffix)
	for i, m := range old.Mounts {
		if !m.RW || m.Type != mount.TypeVolume && m.Type != mount.TypeBind || strings.HasSuffix(m.Source, ".sock") {
			continue
		}
		theirs, ours := m.Source, fmt.Sprintf("%s%s-%d", copyPrefix, name, i)
		if m.Type == mount.TypeVolume {
			theirs = m.Name
		}
		from, to := theirs, ours
		if back {
			if _, err := h.api.VolumeInspect(ctx, ours, client.VolumeInspectOptions{}); err != nil {
				continue // it was never copied
			}
			from, to = ours, theirs
		} else {
			_, _ = h.api.VolumeRemove(ctx, ours, client.VolumeRemoveOptions{Force: true}) // an older copy
			if _, err := h.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: ours, Labels: map[string]string{"com.chowkidar.copy-of": name}}); err != nil {
				return err
			}
		}
		if err := h.help(ctx, old.Image, copyScript, []string{from + ":/from:ro", to + ":/to"}); err != nil {
			return err
		}
	}
	return nil
}

const copyScript = `cd /to && find . -mindepth 1 -maxdepth 1 -exec rm -rf {} + && cp -a /from/. /to/`

// help runs a small script as root in the app's own image, with nothing but the given folders.
func (h *Host) help(ctx context.Context, image, script string, binds []string) error {
	made, err := h.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image:      image,
			Entrypoint: []string{"sh", "-c", script},
			User:       "0:0",
			Labels:     map[string]string{helperLabel: "copy"},
		},
		HostConfig: &container.HostConfig{Binds: binds, NetworkMode: "none"},
	})
	if err != nil {
		return err
	}
	defer func() {
		_, _ = h.api.ContainerRemove(context.WithoutCancel(ctx), made.ID, client.ContainerRemoveOptions{Force: true})
	}()
	wait := h.api.ContainerWait(ctx, made.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := h.api.ContainerStart(ctx, made.ID, client.ContainerStartOptions{}); err != nil {
		return err
	}
	select {
	case end := <-wait.Result:
		if end.StatusCode != 0 {
			return fmt.Errorf("it ended with code %d", end.StatusCode)
		}
		return nil
	case err := <-wait.Error:
		return err
	}
}

// One reads the state of a single app.
func (h *Host) One(ctx context.Context, app string) (rules.Reading, error) {
	all, err := h.Look(ctx)
	if err != nil {
		return rules.Reading{}, err
	}
	in, ok := all[app]
	if !ok {
		return rules.Reading{Result: rules.Bad, Why: "it is gone"}, nil
	}
	return in.Reading, nil
}

// Clean removes data copies older than the given time, and an old image if nothing
// uses it.
func (h *Host) Clean(ctx context.Context, before time.Time, images []string) error {
	list, err := h.api.VolumeList(ctx, client.VolumeListOptions{Filters: make(client.Filters).Add("label", "com.chowkidar.copy-of")})
	if err != nil {
		return err
	}
	for _, v := range list.Items {
		if made, err := time.Parse(time.RFC3339, v.CreatedAt); err == nil && made.Before(before) {
			if _, err := h.api.VolumeRemove(ctx, v.Name, client.VolumeRemoveOptions{}); err != nil {
				return err
			}
		}
	}
	for _, id := range images {
		_, _ = h.api.ImageRemove(ctx, id, client.ImageRemoveOptions{}) // refused while something uses it, which is right
	}
	return nil
}

// Tag gives an image that is already here a name.
func (h *Host) Tag(ctx context.Context, id, image string) error {
	_, err := h.api.ImageTag(ctx, client.ImageTagOptions{Source: id, Target: image})
	return err
}
