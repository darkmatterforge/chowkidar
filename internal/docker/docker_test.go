package docker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
)

// daemon stands in for Docker: it answers the few calls the package makes.
func daemon(t *testing.T, list []map[string]any, inspect map[string]any) (*Host, *[]string) {
	t.Helper()
	var did []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.44")
		w.Header().Set("Content-Type", "application/json")
		switch _, path, _ := strings.Cut(r.URL.Path, "/containers/"); {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			_, _ = io.WriteString(w, "OK")
		case path == "json":
			_ = json.NewEncoder(w).Encode(list)
		case strings.HasSuffix(path, "/json"):
			id := strings.TrimSuffix(path, "/json")
			full, ok := inspect[id]
			if !ok {
				full = map[string]any{"Id": id}
			}
			if id == "gone" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"message":"no such container"}`)
				return
			}
			_ = json.NewEncoder(w).Encode(full)
		default:
			did = append(did, path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	h, err := New(Config{Name: "tower", Address: srv.URL, SelfID: "self"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close() })
	return h, &did
}

func TestLook(t *testing.T) {
	c := func(id, state, status string) map[string]any {
		return map[string]any{"Id": id, "Names": []string{"/" + id}, "State": state, "Status": status}
	}
	h, _ := daemon(t, []map[string]any{
		c("ok", "running", "Up 2 hours (healthy)"),
		c("plain", "running", "Up 2 hours"),
		c("ill", "running", "Up 2 hours (unhealthy)"),
		c("slow", "running", "Up 2 seconds (health: starting)"),
		c("loop", "restarting", "Restarting (1) 5 seconds ago"),
		c("done", "exited", "Exited (0) 2 hours ago"),
		c("stopped", "exited", "Exited (143) 2 hours ago"),
		c("killed", "exited", "Exited (137) 2 hours ago"),
		c("oom", "exited", "Exited (137) 2 hours ago"),
		c("gone", "exited", "Exited (137) 1 second ago"),
		c("crash", "exited", "Exited (2) 2 hours ago"),
		c("new", "created", "Created"),
		c("held", "paused", "Up 2 hours (Paused)"),
		c("going", "removing", "Removal In Progress"),
		c("selfish", "running", "Up 2 hours (unhealthy)"),
	}, map[string]any{
		"slow": map[string]any{
			"Config": map[string]any{"Env": []string{"MODE=fast"}, "Healthcheck": map[string]any{"StartPeriod": int64(3 * time.Minute)}},
		},
		"killed": map[string]any{"State": map[string]any{"OOMKilled": false}},
		"oom":    map[string]any{"State": map[string]any{"OOMKilled": true}},
	})
	got, err := h.Look(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]rules.Result{
		"ok": rules.Good, "plain": rules.Good, "ill": rules.Bad, "slow": rules.Starting, "loop": rules.Restarting,
		"done": rules.StoppedClean, "stopped": rules.StoppedClean, "killed": rules.StoppedClean, "oom": rules.Bad,
		"crash": rules.Bad, "new": rules.StoppedClean, "held": rules.StoppedClean,
	}
	for name, res := range want {
		if got[name].Result != res {
			t.Errorf("%s: %+v, want %s", name, got[name], res)
		}
	}
	if len(got) != len(want) {
		t.Errorf("saw %d containers, want %d: Chowkidar itself and the two being removed don't count", len(got), len(want))
	}
	if got["slow"].Grace != 3*time.Minute || got["slow"].Env[0] != "MODE=fast" || got["crash"].Why != "crashed with code 2" {
		t.Errorf("%+v %+v", got["slow"], got["crash"])
	}
}

func TestAct(t *testing.T) {
	h, did := daemon(t, nil, nil)
	for _, a := range []string{"restart", "start", "stop"} {
		if err := h.Act(t.Context(), "web", a); err != nil {
			t.Error(err)
		}
	}
	if want := []string{"web/restart", "web/start", "web/stop"}; !slices.Equal(*did, want) {
		t.Errorf("did %v, want %v", *did, want)
	}
	if err := h.Act(t.Context(), "web", "explode"); err == nil {
		t.Error("an unknown action must fail")
	}
}

func TestReaching(t *testing.T) {
	for in, want := range map[string]string{"/var/run/docker.sock": "unix:///var/run/docker.sock", "https://edge:2376": "tcp://edge:2376", "tcp://edge:2375": "tcp://edge:2375"} {
		if got := address(in); got != want {
			t.Errorf("address(%q)=%q, want %q", in, got, want)
		}
	}
	if _, err := New(Config{Name: "edge", Address: "tcp://edge:2376", CA: "nonsense"}); err == nil {
		t.Error("an unreadable certificate must be reported")
	}
	h, err := New(Config{Name: "edge", Address: "tcp://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := h.Look(ctx); err == nil {
		t.Error("an offline host must say so")
	}
}

func TestSecureHost(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.44")
		_, _ = io.WriteString(w, "[]")
	}))
	defer srv.Close()
	for skip, ok := range map[bool]bool{true: true, false: false} {
		cfg := Config{Name: "edge", Address: srv.URL, SkipVerify: skip}
		if !skip {
			cfg.CA = ownCA // some other authority
		}
		h, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Look(t.Context()); (err == nil) != ok {
			t.Errorf("skip=%v: %v", skip, err)
		}
	}
}

// ownCA is a certificate that signed nothing here.
const ownCA = `-----BEGIN CERTIFICATE-----
MIIBkDCCATWgAwIBAgIUEAmVU0VsuEfju9O56PcuDpcIbigwCgYIKoZIzj0EAwIw
HDEaMBgGA1UEAwwRYW5vdGhlciBhdXRob3JpdHkwIBcNMjYxMjIzMDI0NDAxWhgP
MjEyNjExMjkwMjQ0MDFaMBwxGjAYBgNVBAMMEWFub3RoZXIgYXV0aG9yaXR5MFkw
EwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE+adoORHqNasiC5tkblKnpcJ6DBs6KWh5
Lqzl4hF0dq7qq0CTt4y2XCPObpexyK+rxH/YW/Zkwlw+l5bU5roUdqNTMFEwHQYD
VR0OBBYEFHZDu9AIebYJGvR7hUH5kglyl79GMB8GA1UdIwQYMBaAFHZDu9AIebYJ
GvR7hUH5kglyl79GMA8GA1UdEwEB/wQFMAMBAf8wCgYIKoZIzj0EAwIDSQAwRgIh
AIYKZNHd3pSwoOEh7Pr0ww/IPTu+YzX2Xbu2Sge5CAkSAiEAosMNDLdDDVc5z1+T
oT3ECFXcuSIDNRmXWffFQsTlHyM=
-----END CERTIFICATE-----
`
