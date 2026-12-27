//go:build docker

package docker

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestSwapKeepsEverythingAndCanGoBack(t *testing.T) {
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}
	clean := func() {
		_ = exec.Command("docker", "rm", "-f", "ck-swap", "ck-swap"+asideSuffix, "ck-next-door").Run()
		_ = exec.Command("docker", "volume", "rm", "-f", "ck-named", copyPrefix+"ck-swap-0", copyPrefix+"ck-swap-1").Run()
		_ = exec.Command("docker", "network", "rm", "ck-net").Run()
	}
	clean()
	t.Cleanup(clean)
	build := func(tag, version string) {
		cmd := exec.Command("docker", "build", "-q", "-t", tag, "-")
		cmd.Stdin = strings.NewReader(
			"FROM busybox\nENV VERSION=" + version + "\nLABEL v=" + version + "\nVOLUME /data\nCMD [\"sleep\",\"" + version + "000\"]\n",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	build("ck-img:1", "1")
	build("ck-img:2", "2")
	run("network", "create", "ck-net")
	run(
		"run",
		"-d",
		"--name",
		"ck-swap",
		"--restart=unless-stopped",
		"--network=ck-net",
		"--network-alias=shop",
		"-e",
		"MINE=yes",
		"-l",
		"team=media",
		"-v",
		"ck-named:/conf",
		"--memory=64m",
		"-p",
		"127.0.0.1::80",
		"ck-img:1",
	)
	run("exec", "ck-swap", "sh", "-c", "echo old > /data/f; echo old > /conf/f")
	h, err := New(Config{ID: "here", Address: "/var/run/docker.sock"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	facts := func() string {
		return run(
			"inspect",
			"-f",
			"{{.Config.Image}} {{.HostConfig.RestartPolicy.Name}} {{.HostConfig.Memory}} {{index .Config.Labels \"team\"}} v{{index .Config.Labels \"v\"}} {{.Config.Cmd}}",
			"ck-swap",
		) +
			" " + run(
			"exec",
			"ck-swap",
			"sh",
			"-c",
			"echo $MINE $VERSION $(cat /data/f /conf/f)",
		) + " " + run(
			"run",
			"--rm",
			"--network=ck-net",
			"busybox",
			"sh",
			"-c",
			"ping -c1 -W2 shop >/dev/null 2>&1 && echo found",
		)
	}
	before := facts()
	if want := "ck-img:1 unless-stopped 67108864 media v1 [sleep 1000] yes 1 old old found"; before != want {
		t.Fatalf("set up as %q, want %q", before, want)
	}

	if err := h.Replace(ctx, "ck-swap", "ck-img:2", true); err != nil {
		t.Fatal(err)
	}
	if got, want := facts(), "ck-img:2 unless-stopped 67108864 media v2 [sleep 2000] yes 2 old old found"; got != want {
		t.Errorf("after the update:\n%q, want\n%q", got, want)
	}
	if seen, _ := h.Look(ctx); len(seen) == 0 || seen["ck-swap"+asideSuffix].Why != "" {
		t.Error("the one set aside must not show up as an app")
	}
	run("exec", "ck-swap", "sh", "-c", "echo spoiled > /data/f; echo spoiled > /conf/f; touch /data/extra")
	if err := h.Undo(ctx, "ck-swap"); err != nil {
		t.Fatal(err)
	}
	if got := facts(); got != before {
		t.Errorf("after going back:\n%q, want\n%q", got, before)
	}
	if out, err := exec.Command("docker", "exec", "ck-swap", "ls", "/data/extra").CombinedOutput(); err == nil {
		t.Errorf("the data isn't as it was: %s", out)
	}
	if err := h.Undo(ctx, "ck-swap"); err != nil {
		t.Errorf("going back twice must do no harm: %v", err)
	}

	if err := h.Replace(ctx, "ck-swap", "ck-img:2", false); err != nil {
		t.Fatal(err)
	}
	if err := h.Keep(ctx, "ck-swap"); err != nil {
		t.Fatal(err)
	}
	if out := run("ps", "-a", "--format", "{{.Names}}"); strings.Contains(out, asideSuffix) ||
		run("exec", "ck-swap", "cat", "/data/f") != "old" {
		t.Errorf("left behind: %s", out)
	}
	if err := h.Replace(ctx, "ck-swap", "ck-img:missing", false); err == nil {
		t.Error("an image that isn't there must fail")
	}
	if got := run("inspect", "-f", "{{.Config.Image}} {{.State.Running}}", "ck-swap"); got != "ck-img:2 true" {
		t.Errorf("a failed swap must leave the old one running: %s", got)
	}
	run("run", "-d", "--name", "ck-next-door", "--network=container:ck-swap", "busybox", "sleep", "99")
	if err := h.Replace(ctx, "ck-swap", "ck-img:1", false); err == nil || !strings.Contains(err.Error(), "ck-next-door uses its network") {
		t.Errorf("%v", err)
	}
	if err := h.Clean(ctx, time.Now().Add(time.Hour), nil); err != nil {
		t.Error(err)
	}
	if out := run("volume", "ls", "-q"); strings.Contains(out, copyPrefix) {
		t.Errorf("old copies must go: %s", out)
	}
}
