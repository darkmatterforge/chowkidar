// Package script runs the shell scripts people write for their checks and fixes.
package script

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Result is how a script ended.
type Result struct {
	Code   int
	Output string // both streams, shortened
	Took   time.Duration
}

// Last returns the last line it printed, which is what people get to see.
func (r Result) Last() string {
	out := strings.TrimSpace(r.Output)
	return out[strings.LastIndex(out, "\n")+1:]
}

// Tail returns the end of what it printed, at most n bytes of it.
func (r Result) Tail(n int) string { return tail(strings.TrimSpace(r.Output), n) }

const keep = 16 << 10

// Run runs a script with the given arguments. A script that ends with any code is not
// an error; one that could not run, or was stopped, is.
func Run(ctx context.Context, text string, env []string, args ...string) (Result, error) {
	if strings.TrimSpace(text) == "" {
		return Result{}, errors.New("the script is empty")
	}
	f, err := os.CreateTemp("", "chowkidar-*.sh")
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.WriteString(strings.ReplaceAll(text, "\r\n", "\n"))
	if err := errors.Join(err, f.Close()); err != nil {
		return Result{}, err
	}
	cmd := exec.CommandContext(
		ctx,
		shell(text),
		append([]string{f.Name()}, args...)...) // #nosec G204 -- a person's own script, run by a known shell
	cmd.Env = append(append(os.Environ(), "CHOWKIDAR=1"), env...)
	cmd.WaitDelay = time.Second // don't wait for ever on something it left running
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	began := time.Now()
	err = cmd.Run()
	r := Result{Code: cmd.ProcessState.ExitCode(), Output: tail(out.String(), keep), Took: time.Since(began)}
	var ended *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return r, fmt.Errorf("the script was stopped after %s", r.Took.Round(time.Second))
	case errors.As(err, &ended):
		return r, nil
	}
	return r, err
}

// shell picks the shell the first line asks for, if it is one we know and have.
func shell(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	if strings.HasPrefix(first, "#!") && strings.Contains(first, "bash") {
		if path, err := exec.LookPath("bash"); err == nil {
			return path
		}
	}
	return "/bin/sh"
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + strings.ToValidUTF8(s[len(s)-n:], "")
	}
	return s
}
