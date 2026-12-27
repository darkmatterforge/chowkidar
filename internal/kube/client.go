package kube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"chowkidar/internal/certs"
)

// Where Kubernetes puts the account of a pod.
const accountDir = "/var/run/secrets/kubernetes.io/serviceaccount/"

// errGone means that the thing asked for isn't there.
var errGone = errors.New("it isn't there any more")

// conn asks one cluster's API. It speaks plain JSON over HTTP, so the few calls needed
// don't bring the whole Kubernetes library into the image.
type conn struct {
	base  string
	token func() (string, error)
	http  *http.Client
}

// connect prepares a connection. Without an address it uses the account of the pod that
// Chowkidar runs in.
func connect(c Config) (*conn, error) {
	token := func() (string, error) { return c.Token, nil }
	if c.Address == "" {
		host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
		if host == "" {
			return nil, errors.New("it needs an address, because Chowkidar doesn't run inside a cluster itself")
		}
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		ca, err := os.ReadFile(accountDir + "ca.crt")
		if err != nil {
			return nil, err
		}
		c.Address, c.CA = "https://"+host+":"+port, string(ca)
		token = func() (string, error) { // Kubernetes replaces it every hour or so
			raw, err := os.ReadFile(accountDir + "token")
			return string(bytes.TrimSpace(raw)), err
		}
	}
	secure, err := certs.Config(c.CA, c.Cert, c.Key, c.SkipVerify)
	if err != nil {
		return nil, err
	}
	return &conn{
		base:  strings.TrimRight(c.Address, "/"),
		token: token,
		http:  &http.Client{Transport: &http.Transport{TLSClientConfig: secure, ForceAttemptHTTP2: true}},
	}, nil
}

func (c *conn) get(ctx context.Context, path string, out any) error {
	return c.ask(ctx, http.MethodGet, path, "", nil, out)
}

// patch changes only the fields in body. Lists are merged by name, as kubectl does.
func (c *conn) patch(ctx context.Context, path string, body any) error {
	return c.ask(ctx, http.MethodPatch, path, "application/strategic-merge-patch+json", body, nil)
}

func (c *conn) ask(ctx context.Context, method, path, kind string, body, out any) error {
	var send io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		send = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, send)
	if err != nil {
		return err
	}
	token, err := c.token()
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= http.StatusBadRequest {
		return refused(res)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// refused says in words why the cluster said no.
func refused(res *http.Response) error {
	var said struct{ Message string }
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	_ = json.Unmarshal(raw, &said)
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return errors.New("the cluster doesn't accept this token")
	case http.StatusForbidden:
		return fmt.Errorf("the token isn't allowed to: %s", said.Message)
	case http.StatusNotFound:
		return errGone
	}
	if said.Message == "" {
		said.Message = http.StatusText(res.StatusCode)
	}
	return fmt.Errorf("the cluster answered %d: %s", res.StatusCode, said.Message)
}
