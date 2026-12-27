package probe

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

type when = map[string]string

func ask(t *testing.T, target Target) Answer {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	return Ask(ctx, target, http.DefaultClient)
}

// expect checks many rules against one target: what is written is the failure, or "" for healthy.
func expect(t *testing.T, base Target, cases map[string]when) {
	t.Helper()
	for want, on := range cases {
		base.Expect = on
		a := ask(t, base)
		if ok := strings.HasPrefix(want, "healthy"); a.Healthy != ok || !ok && !strings.Contains(a.Why, want) {
			t.Errorf("%v: healthy=%v why=%q, want %q", on, a.Healthy, a.Why, want)
		}
	}
}

func TestWebsite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); r.URL.Path == "/private" && u+p != "ab" && r.Header.Get("Authorization") != "Bearer T" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"status":"ok","n":7,"items":[{"id":3}]}`)
	}))
	defer srv.Close()
	expect(t, Target{Kind: "http", Address: srv.URL}, map[string]when{
		"healthy": {
			"status":   "200 to 299",
			"contains": "ok",
			"json":     "$.status = ok",
			"faster":   "5 s",
		}, "healthy with a number": {"json": "$.n = 7"}, "healthy with a list": {"json": "$.items[0].id = 3"},
		"status code 200": {
			"status": "301, 400-499",
		}, "doesn't contain": {"contains": "nope"}, "$.status is ok, expected bad": {"json": "$.status = bad"},
		"is missing": {
			"json": "$.a.b = 1",
		}, "needs an =": {"json": "$.a"}, "above 0 ms": {"faster": "0ms"}, "isn't a time": {"faster": "soon"},
	})
	expect(t, Target{Kind: "http", Address: srv.URL + "/private"}, map[string]when{"status code 401": {}})
	expect(t, Target{Kind: "http", Address: srv.URL + "/private", User: "a", Password: "b"}, map[string]when{"healthy": {}})
	expect(t, Target{Kind: "http", Address: srv.URL + "/private", Token: "T"}, map[string]when{"healthy": {}})
	expect(t, Target{Kind: "http", Address: "http://127.0.0.1:1"}, map[string]when{"refused": {}})
}

func TestCertificate(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	at := strings.TrimPrefix(srv.URL, "https://")
	expect(t, Target{Kind: "certificate", Address: at}, map[string]when{
		"healthy": {"cert": "14 days", "name": ""}, "expires in": {"cert": "99999 days"},
	})
	expect(t, Target{Kind: "http", Address: srv.URL}, map[string]when{"certificate": {}}) // not one we trust
	expect(t, Target{Kind: "http", Address: srv.URL, SkipVerify: true}, map[string]when{"healthy": {"status": "404", "cert": "1 day"}})
}

func TestPortAndPing(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, p, _ := net.SplitHostPort(l.Addr().String())
	expect(t, Target{Kind: "tcp", Address: "127.0.0.1", Port: p}, map[string]when{"healthy": {"faster": "1s"}})
	_ = l.Close()
	expect(t, Target{Kind: "tcp", Address: "127.0.0.1", Port: p}, map[string]when{"refused": {}})

	if _, _, err := echoSocket(net.IPv4(127, 0, 0, 1)); err != nil {
		t.Skip(err)
	}
	expect(t, Target{Kind: "ping", Address: "127.0.0.1"}, map[string]when{"healthy": {"loss": "20%", "roundtrip": "500 ms"}})
}

func TestDNS(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil {
				continue
			}
			m.Response, m.Additionals = true, nil
			if q := m.Questions[0]; q.Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{
					{
						Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: 1},
						Body:   &dnsmessage.AResource{A: [4]byte{192, 0, 2, 10}},
					},
				}
			}
			raw, _ := m.Pack()
			_, _ = conn.WriteTo(raw, from)
		}
	}()
	expect(t, Target{Kind: "dns", Address: "home.example.", Server: conn.LocalAddr().String()}, map[string]when{
		"healthy": {"gives": "192.0.2.10"}, "expected 192.0.2.99": {"gives": "192.0.2.99"},
	})
	expect(t, Target{Kind: "dns", Address: "home.example.", Record: "SRV"}, map[string]when{"can't be looked up": {}})
}

func TestScriptAndHeartbeat(t *testing.T) {
	expect(
		t,
		Target{Kind: "script", Script: "echo disk 71% full; exit 0"},
		map[string]when{"healthy": {"output": "disk"}, "disk 71% full": {"exit": "2"}, "output doesn't contain": {"output": "x"}},
	)
	expect(t, Target{Kind: "script", Script: "echo disk full; exit 1"}, map[string]when{"disk full": {}})

	now := time.Now().UTC()
	expect(t, Target{Kind: "heartbeat"}, map[string]when{"healthy": {"every": "1h"}})
	expect(
		t,
		Target{Kind: "heartbeat", Last: now.Add(-2 * time.Hour), LastOK: true},
		map[string]when{"healthy": {"every": "3 hours", "said": ""}, "no signal for": {"every": "1 hour"}},
	)
	expect(t, Target{Kind: "heartbeat", Last: now.Add(-time.Minute)}, map[string]when{"reported a failure": {"said": ""}})
	deadline := now.Add(-time.Hour).Format("15:04")
	expect(t, Target{Kind: "heartbeat", Last: now.Add(-3 * time.Hour)}, map[string]when{"healthy": {"by": deadline}})
	expect(t, Target{Kind: "heartbeat", Last: now.Add(-49 * time.Hour)}, map[string]when{"no signal since": {"by": deadline}})
}

func TestSlowIsCutOff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if a := Ask(ctx, Target{Kind: "script", Script: "sleep 9"}, nil); a.Healthy || !strings.HasPrefix(a.Why, "no response within") {
		t.Errorf("%+v", a)
	}
	if a := Ask(ctx, Target{Kind: "tea"}, nil); a.Healthy || !strings.Contains(a.Why, "tea") {
		t.Errorf("%+v", a)
	}
	if !slices.IsSorted(Kinds()) || len(Kinds()) != 12 {
		t.Error(Kinds())
	}
}

func TestLength(t *testing.T) {
	for in, want := range map[string]time.Duration{"200 ms": 200 * time.Millisecond, "1.5s": 1500 * time.Millisecond, "5 minutes": 5 * time.Minute, "14 Days": 14 * 24 * time.Hour, "1 hour": time.Hour} {
		if got, err := Length(in); err != nil || got != want {
			t.Errorf("%q: %v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ms", "5 parsecs", "-1s"} {
		if _, err := Length(in); err == nil {
			t.Errorf("%q must be refused", in)
		}
	}
}
