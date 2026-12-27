package legacy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

type oldEntry struct {
	Timestamp     time.Time `json:"timestamp"`
	ContainerName string    `json:"containerName"`
	Reason        string    `json:"reason"`
	Action        string    `json:"action"`
	Attempt       int       `json:"attempt"`
	Status        string    `json:"status"`
	Error         string    `json:"error"`
	Output        string    `json:"output"`
}

// gap is the longest silence between two old entries that still counts as measured.
const gap = 15 * time.Minute

// History moves the old event file into the new store: each action becomes a
// decision, and the health checks between them become uptime. The old file never
// said which host an app was on, so it all goes to the local one.
func History(dir string, to store.Filler) (moved, broken int, err error) {
	f, err := os.Open(filepath.Join(dir, "data", "action-history.json")) // #nosec G304 -- a fixed name
	if errors.Is(err, fs.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = f.Close() }()

	open := map[string]store.Span{}
	in := bufio.NewReaderSize(f, 1<<20)
	for {
		line, readErr := in.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var e oldEntry
			if json.Unmarshal(line, &e) != nil || e.Timestamp.IsZero() || e.ContainerName == "" {
				broken++
			} else if err := add(e, open, to); err != nil {
				return moved, broken, err
			} else {
				moved++
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return moved, broken, fmt.Errorf("read the old history: %w", readErr)
		}
	}
	for _, sp := range open {
		if err := to.Span(sp); err != nil {
			return moved, broken, err
		}
	}
	return moved, broken, nil
}

func add(e oldEntry, open map[string]store.Span, to store.Filler) error {
	name := strings.TrimPrefix(e.ContainerName, "/")
	app := rules.App{Host: settings.Local, Name: name}
	if ev, ok := decision(e); ok {
		if err := to.Decision(store.Entry{At: e.Timestamp, App: app, Event: ev}); err != nil {
			return err
		}
	}
	mood := rules.Down
	switch e.Status {
	case "healthy", "recovered":
		mood = rules.Up
	case "skipped":
		if e.Error != "cooldown active" {
			mood = rules.Unmeasured // maintenance
		}
	}
	was, ok := open[name]
	near := ok && e.Timestamp.Sub(was.Until) <= gap && !e.Timestamp.Before(was.Until)
	if near && was.Mood == mood {
		was.Until = e.Timestamp
		open[name] = was
		return nil
	}
	start := e.Timestamp
	if near {
		start = was.Until
	}
	open[name] = store.Span{App: app, Since: start, Until: e.Timestamp, Mood: mood}
	if ok {
		return to.Span(was)
	}
	return nil
}

func decision(e oldEntry) (rules.Event, bool) {
	switch e.Status {
	case "success":
		return rules.Event{Kind: rules.Fix, Action: e.Action, Try: e.Attempt, Why: e.Reason, Said: e.Output}, true
	case "failed":
		return rules.Event{
			Kind:   rules.Waiting,
			Action: e.Action,
			Try:    e.Attempt,
			Why:    "the action failed: " + e.Error,
			Said:   e.Output,
		}, true
	case "exhausted":
		return rules.Event{Kind: rules.GaveUp, Try: e.Attempt, Why: e.Reason + ", and every try was used"}, true
	case "recovered":
		return rules.Event{Kind: rules.Recovered, Why: "healthy again"}, true
	}
	return rules.Event{}, false // health checks and skipped scans are uptime, not decisions
}
