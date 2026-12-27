package registry

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	testreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

func TestNewestKeepsTheShape(t *testing.T) {
	tags := strings.Fields("latest 1.26 1.27 1.27.3 1.28 1.28-alpine 1.29-alpine 2.0 2.1-beta v3.0 20240101 1.30-rc1 9999.1")
	for now, want := range map[string]string{"1.27": "2.0", "1.28-alpine": "1.29-alpine", "1.27.3": "1.27.3", "v3.0": "v3.0", "2.1-beta": "2.1-beta"} {
		v, ok := parse(now)
		if got := newest(v, tags, true); !ok || got.text != want {
			t.Errorf("%s became %s, want %s", now, got.text, want)
		}
	}
	if v, _ := parse("1.27"); newest(v, tags, false).text != "1.28" {
		t.Error("a small update must not hide behind a big one")
	}
	for _, tag := range []string{"latest", "alpine", "stable-1", "1.x"} {
		if _, ok := parse(tag); ok {
			t.Errorf("%q isn't a version", tag)
		}
	}
}

func TestFind(t *testing.T) {
	open := testreg.New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); strings.Contains(r.URL.Path, "/private/") && u+p != "robotpw" {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		open.ServeHTTP(w, r)
	}))
	defer srv.Close()
	host, login := strings.TrimPrefix(srv.URL, "http://"), Login{User: "robot", Password: "pw"}
	digests := map[string]string{}
	for _, at := range []string{"/app:1.4.0", "/app:1.5.2", "/app:2.0.0", "/app:latest"} {
		img, _ := random.Image(64, 1)
		d, _ := img.Digest()
		digests[at] = d.String()
		ref, _ := name.ParseReference(host + "/private" + at)
		push := remote.WithTransport(authed{http.DefaultTransport})
		if err := remote.Write(ref, img, push); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		image   string
		sameTag bool
		want    Newest
	}{
		{"/app:1.4.0", false, Newest{"1.5.2", digests["/app:1.5.2"], "2.0.0"}},
		{"/app:1.4.0", true, Newest{"1.4.0", digests["/app:1.4.0"], ""}},
		{"/app:latest", false, Newest{"latest", digests["/app:latest"], ""}},
	} {
		got, err := Find(t.Context(), host+"/private"+tc.image, tc.sameTag, login, http.DefaultTransport)
		if err != nil || got != tc.want {
			t.Errorf("%s: %+v %v, want %+v", tc.image, got, err, tc.want)
		}
	}
	if _, err := Find(t.Context(), host+"/private/app:latest", false, Login{}, http.DefaultTransport); !errors.Is(err, ErrNoLogin) {
		t.Error(err)
	}
	if _, err := Find(t.Context(), host+"/none:latest", false, login, http.DefaultTransport); err == nil ||
		!strings.Contains(err.Error(), "doesn't have") {
		t.Error(err)
	}
	if _, err := Find(t.Context(), "app@sha256:"+strings.Repeat("a", 64), false, login, nil); err == nil ||
		!strings.Contains(err.Error(), "pinned") {
		t.Error(err)
	}
}

type authed struct{ http.RoundTripper }

func (a authed) RoundTrip(r *http.Request) (*http.Response, error) {
	r.SetBasicAuth("robot", "pw")
	return a.RoundTripper.RoundTrip(r)
}

func TestNames(t *testing.T) {
	for image, want := range map[string]string{"nginx": "docker.io", "me/app:1": "docker.io", "ghcr.io/a/b": "ghcr.io", "harbor.example.com/x/y:2": "harbor.example.com", "localhost:5000/a": "localhost:5000"} {
		if got, err := Host(image); err != nil || got != want {
			t.Errorf("%s: %s %v", image, got, err)
		}
	}
	if !Same("https://harbor.example.com/", "harbor.example.com") || !Same("docker.io", "docker.io") || Same("ghcr.io", "docker.io") {
		t.Error("the typed address must match its registry")
	}
	for image, want := range map[string]string{"nginx": "nginx:2", "localhost:5000/a": "localhost:5000/a:2", "ghcr.io/a/b:1.0": "ghcr.io/a/b:2"} {
		if got, err := With(image, "2"); err != nil || got != want {
			t.Errorf("%s: %s %v", image, got, err)
		}
	}
}

func TestTrySignsIn(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u+p != "robotpw" {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	good := Login{User: "robot", Password: "pw", SkipVerify: true}
	if err := Try(t.Context(), srv.URL, good, &http.Transport{}); err != nil {
		t.Error(err)
	}
	bad := good
	bad.Password = "no"
	if err := Try(t.Context(), srv.URL, bad, &http.Transport{}); err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Error(err)
	}
	good.SkipVerify = false
	if err := Try(t.Context(), srv.URL, good, &http.Transport{}); err == nil {
		t.Error("an unknown certificate must stop it")
	}
}
