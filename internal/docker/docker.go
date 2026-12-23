// Package docker looks at the containers of one Docker host and starts, stops and
// restarts them.
package docker

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"chowkidar/internal/rules"
)

// Config says how to reach a host.
type Config struct {
	Name       string
	Address    string // a socket path, or tcp://host:port
	CA         string // certificates and key as PEM text
	Cert       string
	Key        string
	SkipVerify bool
	SelfID     string // Chowkidar's own container, which it never touches
}

// Host is one Docker host.
type Host struct {
	name, selfID string
	api          *client.Client
}

// New returns a host. It connects on first use, so an offline host is not an error.
func New(c Config) (*Host, error) {
	var opts []client.Opt
	secure, err := c.tls()
	if err != nil {
		return nil, fmt.Errorf("certificates of %s: %w", c.Name, err)
	}
	if secure != nil {
		opts = append(opts, client.WithHTTPClient(&http.Client{Transport: &http.Transport{TLSClientConfig: secure}}))
	}
	api, err := client.New(append(opts, client.WithHost(address(c.Address)))...)
	if err != nil {
		return nil, fmt.Errorf("address of %s: %w", c.Name, err)
	}
	return &Host{name: c.Name, selfID: c.SelfID, api: api}, nil
}

func address(a string) string {
	if strings.HasPrefix(a, "/") {
		return "unix://" + a
	}
	if scheme, rest, ok := strings.Cut(a, "://"); ok && (scheme == "http" || scheme == "https") {
		return "tcp://" + rest
	}
	return a
}

func (c Config) tls() (*tls.Config, error) {
	if c.CA == "" && c.Cert == "" && c.Key == "" && !c.SkipVerify {
		return nil, nil
	}
	out := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: c.SkipVerify} // #nosec G402 -- a setting, off by default
	if c.CA != "" {
		out.RootCAs = x509.NewCertPool()
		if !out.RootCAs.AppendCertsFromPEM([]byte(c.CA)) {
			return nil, errors.New("the CA certificate can't be read")
		}
	}
	if c.Cert != "" || c.Key != "" {
		pair, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
		if err != nil {
			return nil, err
		}
		out.Certificates = []tls.Certificate{pair}
	}
	return out, nil
}

// Name returns the host's name.
func (h *Host) Name() string { return h.name }

// Close ends the connection.
func (h *Host) Close() error { return h.api.Close() }

// Look reads the state of every container.
func (h *Host) Look(ctx context.Context) (map[string]rules.Reading, error) {
	list, err := h.api.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	out := make(map[string]rules.Reading, len(list.Items))
	for _, c := range list.Items {
		if len(c.Names) == 0 || c.State == container.StateRemoving || (h.selfID != "" && strings.HasPrefix(c.ID, h.selfID)) {
			continue
		}
		in, err := h.read(ctx, c)
		if err != nil {
			return nil, err
		}
		out[strings.TrimPrefix(c.Names[0], "/")] = in
	}
	return out, nil
}

func (h *Host) read(ctx context.Context, c container.Summary) (rules.Reading, error) {
	switch c.State {
	case container.StateRunning:
		return h.running(ctx, c)
	case container.StateRestarting:
		return rules.Reading{Result: rules.Restarting, Why: strings.ToLower(c.Status)}, nil
	case container.StateExited, container.StateDead:
		return h.ended(ctx, c)
	case container.StatePaused:
		return rules.Reading{Result: rules.StoppedClean, Why: "paused in Docker"}, nil
	}
	return rules.Reading{Result: rules.StoppedClean, Why: "made but never started"}, nil
}

// running reads health from the status text, which every Docker version fills in.
func (h *Host) running(ctx context.Context, c container.Summary) (rules.Reading, error) {
	switch {
	case strings.Contains(c.Status, "(unhealthy)"):
		return rules.Reading{Result: rules.Bad, Why: "unhealthy"}, nil
	case strings.Contains(c.Status, "(healthy)"):
		return rules.Reading{Result: rules.Good, Why: "healthy"}, nil
	case !strings.Contains(c.Status, "(health: starting)"):
		return rules.Reading{Result: rules.Good, Why: "running, with no health check"}, nil
	}
	in := rules.Reading{Result: rules.Starting, Why: "starting"}
	full, gone, err := h.inspect(ctx, c.ID)
	if err != nil || gone {
		return in, err
	}
	if full.Config != nil && full.Config.Healthcheck != nil {
		in.Grace = full.Config.Healthcheck.StartPeriod
	}
	return in, nil
}

var exitCode = regexp.MustCompile(`\((\d+)\)`)

// Exit codes of a container told to end from outside, as `docker stop` does.
const (
	killed     = 137
	terminated = 143
)

// ended tells a crash from a stop someone asked for.
func (h *Host) ended(ctx context.Context, c container.Summary) (rules.Reading, error) {
	code := -1
	if m := exitCode.FindStringSubmatch(c.Status); m != nil {
		code, _ = strconv.Atoi(m[1])
	}
	switch code {
	case 0, terminated:
		return rules.Reading{Result: rules.StoppedClean, Why: "stopped"}, nil
	case killed:
		full, gone, err := h.inspect(ctx, c.ID)
		if err != nil {
			return rules.Reading{}, err
		}
		if !gone && full.State != nil && full.State.OOMKilled {
			return rules.Reading{Result: rules.Bad, Why: "ran out of memory"}, nil
		}
		return rules.Reading{Result: rules.StoppedClean, Why: "stopped"}, nil
	}
	return rules.Reading{Result: rules.Bad, Why: fmt.Sprintf("crashed with code %d", code)}, nil
}

// inspect treats a container removed since the list was made as gone, not as an error.
func (h *Host) inspect(ctx context.Context, id string) (full container.InspectResponse, gone bool, err error) {
	res, err := h.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return full, true, nil
	}
	return res.Container, false, err
}

// Act runs one action on a container.
func (h *Host) Act(ctx context.Context, app, action string) error {
	var err error
	switch action {
	case "restart":
		_, err = h.api.ContainerRestart(ctx, app, client.ContainerRestartOptions{})
	case "start":
		_, err = h.api.ContainerStart(ctx, app, client.ContainerStartOptions{})
	case "stop":
		_, err = h.api.ContainerStop(ctx, app, client.ContainerStopOptions{})
	default:
		err = fmt.Errorf("%q is not something Docker can do", action)
	}
	return err
}
