package script

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
	r, err := Run(t.Context(), "#!/usr/bin/env bash\necho one\necho \"$1 $DRY_RUN $CHOWKIDAR\" >&2\nexit 3\n", []string{"DRY_RUN=1"}, "web")
	if err != nil || r.Code != 3 || r.Last() != "web 1 1" {
		t.Errorf("%+v %v", r, err)
	}
	if r, err := Run(t.Context(), "echo windows\r\n", nil); err != nil || r.Last() != "windows" {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := Run(t.Context(), " \n", nil); err == nil {
		t.Error("an empty script must be refused")
	}
	if r, _ := Run(t.Context(), "head -c 50000 /dev/zero | tr '\\0' x", nil); len(r.Output) > keep+3 {
		t.Error("the output must be shortened")
	}
}

func TestASlowScriptIsStopped(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := Run(ctx, "sleep 30", nil); err == nil || !strings.Contains(err.Error(), "stopped") || time.Since(began) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(began))
	}
}

func TestShell(t *testing.T) {
	for first, want := range map[string]string{"#!/bin/bash": "bash", "#!/usr/bin/python3": "sh", "echo": "sh"} {
		if got := shell(first + "\n"); !strings.HasSuffix(got, "/"+want) {
			t.Errorf("%s: %s", first, got)
		}
	}
}
