//go:build docker

package probe

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The databases themselves: go test -tags docker -run Real ./internal/probe
func TestRealDatabases(t *testing.T) {
	for _, tc := range []struct {
		name  string
		run   []string
		t     Target
		cases map[string]when
	}{
		{"postgres", []string{"-e", "POSTGRES_PASSWORD=pw", "postgres:alpine"}, Target{Kind: "postgres", User: "postgres", Password: "pw", Query: "SELECT 41 + 1"}, map[string]when{
			"healthy": {"connections": "80%", "lag": "30 seconds", "query": "42", "faster": "5 s"}, "over 1%": {"connections": "1%"}, "returned 42, not 1": {"query": "1"},
		}},
		{"mariadb", []string{"-e", "MARIADB_ROOT_PASSWORD=pw", "mariadb:latest"}, Target{Kind: "mysql", User: "root", Password: "pw", Query: "SELECT 41 + 1"}, map[string]when{
			"healthy": {"connections": "80%", "query": "42"}, "isn't a replica": {"lag": "30 s"}, "returned 42": {"query": "1"},
		}},
		{"redis", []string{"redis:alpine", "redis-server", "--requirepass", "pw", "--maxmemory", "100mb"}, Target{Kind: "redis", Password: "pw"}, map[string]when{
			"healthy": {"memory": "80%", "evicted": "100"}, "its memory is at": {"memory": "0%"},
		}},
		{"mongo", []string{"-e", "MONGO_INITDB_ROOT_USERNAME=u", "-e", "MONGO_INITDB_ROOT_PASSWORD=pw", "mongo:latest"}, Target{Kind: "mongo", User: "u", Password: "pw"}, map[string]when{"healthy": {"primary": ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			full := "ck-probe-" + tc.name
			_ = exec.Command("docker", "rm", "-f", full).Run()
			if out, err := exec.Command("docker", append([]string{"run", "-d", "--name", full}, tc.run...)...).CombinedOutput(); err != nil {
				t.Skipf("no image here: %s", out)
			}
			defer func() { _ = exec.Command("docker", "rm", "-f", full).Run() }()
			ip, _ := exec.Command("docker", "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", full).Output()
			tc.t.Address = strings.TrimSpace(string(ip))
			for end := time.Now().Add(90 * time.Second); time.Now().Before(end) && !ask(t, tc.t).Healthy; {
				time.Sleep(2 * time.Second)
			}
			expect(t, tc.t, tc.cases)
			tc.t.Password = "wrong"
			a := ask(t, tc.t)
			if a.Healthy || a.Why != "it didn't accept the sign-in" {
				t.Errorf("a wrong password: %+v", a)
			}
		})
	}
}
