package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"chowkidar/internal/settings"
	"chowkidar/internal/web"
	"time"
)

func TestIsNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, now string
		want        bool
	}{{"1.0.1", "1.0.0", true}, {"1.10.0", "1.9.9", true}, {"1.0.0", "1.0.0", false}, {"0.5.23", "1.0.0", false}, {"1.0.0", "dev", false}, {"", "1.0.0", false}} {
		if got := isNewer(tc.latest, tc.now); got != tc.want {
			t.Errorf("%s after %s: %v", tc.latest, tc.now, got)
		}
	}
	srv := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"tag_name":"v9.0.0"}`) }),
	)
	defer srv.Close()
	r := &releases{client: srv.Client(), address: srv.URL}
	r.ask(t.Context())
	if got, _ := r.latest.Load().(web.Release); got.Version != "9.0.0" {
		t.Error(r.latest.Load())
	}
}

// The whole program: it starts with no setup, makes a first check from the environment,
// answers, takes a change that needs a fresh engine, and stops cleanly.
func TestTheWholeProgram(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	env := map[string]string{"APP_PATH": t.TempDir(), "APP_PORT": port, "CONTAINER_NAME": "plex,sonarr", "DOCKER_HOST": "tcp://127.0.0.1:1",
		"CLUSTER_ADDRESS": "https://127.0.0.1:1", "CLUSTER_TOKEN": "hush-hush", "CLUSTER_CA": "",
		"WEB_ADDRESS": "http://tower:8080/", "SSO_ISSUER": "https://id.example.com/", "SSO_CLIENT_ID": "chowkidar", "SSO_CLIENT_SECRET": "hush-sso", "SSO_NAME": "Home"}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, func(k string) string { return env[k] }) }()

	base, cookie := "http://127.0.0.1:"+port, ""
	ask := func(method, path, body string) string {
		t.Helper()
		var last error
		for range 100 {
			req, _ := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
			req.Header.Set("Cookie", cookie)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				last = err
				time.Sleep(50 * time.Millisecond)
				continue
			}
			raw, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode == http.StatusServiceUnavailable { // it listens before it is ready
				last = errors.New(string(raw))
				time.Sleep(50 * time.Millisecond)
				continue
			}
			if res.StatusCode != http.StatusOK {
				t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
			}
			if c := res.Header.Get("Set-Cookie"); c != "" {
				cookie, _, _ = strings.Cut(c, ";")
			}
			return string(raw)
		}
		t.Fatal(last)
		return ""
	}
	ask("GET", "/api/health", "")
	ask("POST", "/api/sign-in", `{"user":"me","password":"long enough"}`)
	var got struct {
		Settings map[string]any
		Version  int
	}
	if err := json.Unmarshal([]byte(ask("GET", "/api/settings", "")), &got); err != nil {
		t.Fatal(err)
	}
	if checks, _ := got.Settings["checks"].([]any); len(checks) != 1 {
		t.Errorf("the environment names what to watch: %v", got.Settings["checks"])
	}
	if hosts, _ := got.Settings["hosts"].([]any); len(hosts) != 2 || hosts[1].(map[string]any)["kind"] != "kubernetes" ||
		strings.Contains(fmt.Sprint(hosts), "hush-hush") {
		t.Errorf("the environment names a cluster, and its token stays a secret: %v", got.Settings["hosts"])
	}
	if sso := got.Settings["signIn"].(map[string]any)["sso"].(map[string]any); sso["on"] != true || sso["name"] != "Home" ||
		strings.Contains(fmt.Sprint(sso), "hush-sso") {
		t.Errorf("the environment sets up single sign-on, and its secret stays one: %v", sso)
	}
	if at := got.Settings["server"].(map[string]any)["webAddress"]; at != "http://tower:8080" {
		t.Errorf("web address %v", at)
	}
	got.Settings["server"].(map[string]any)["sideBySide"] = 5
	body, _ := json.Marshal(got)
	ask("PUT", "/api/settings", string(body))
	time.Sleep(1500 * time.Millisecond) // it starts afresh within a second
	if !strings.Contains(ask("GET", "/api/settings", ""), `"sideBySide":5`) {
		t.Error("the change was lost")
	}
	stop()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestTheEnvironmentMapsGroupsToRoles(t *testing.T) {
	in := settings.Defaults().SignIn
	in.SSO.Claim = "roles"
	env := map[string]string{"SSO_ADMINS": "authentik Admins, ops", "SSO_NEWCOMERS": "nobody", "SSO_SCOPES": "groups"}
	if err := obeySSO(&in, "https://id", func(k string) string { return env[k] }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(in.SSO.Roles[settings.MayAll], []string{"authentik Admins", "ops"}) || in.SSO.Newcomer != "" || in.SSO.Claim != "roles" ||
		!slices.Equal(in.SSO.Scopes, []string{"groups"}) {
		t.Errorf("%+v", in)
	}
	env["SSO_NEWCOMERS"] = "Nobody I know"
	if obeySSO(&in, "https://id", func(k string) string { return env[k] }) == nil {
		t.Error("a role that doesn't exist must be said")
	}
}
