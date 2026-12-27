// Package logfile writes the log to one file a day and removes the old ones.
package logfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	before = "app-"
	after  = ".log"
)

// Writer writes to today's file in its folder.
type Writer struct {
	dir  string
	keep time.Duration // 0: for ever
	now  func() time.Time

	mu   sync.Mutex
	day  string
	file *os.File
}

// New returns a writer that keeps files for the given time.
func New(dir string, keep time.Duration) *Writer {
	return &Writer{dir: dir, keep: keep, now: time.Now}
}

// Write adds to today's file, and starts a new one after midnight.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if day := w.now().Format(time.DateOnly); w.file == nil || day != w.day {
		if err := w.turn(day); err != nil {
			return 0, err
		}
	}
	return w.file.Write(p)
}

func (w *Writer) turn(day string) error {
	if err := os.MkdirAll(w.dir, 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(
		filepath.Join(w.dir, before+day+after),
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		0o600,
	) // #nosec G304 -- a fixed name in the config folder
	if err != nil {
		return err
	}
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file, w.day = f, day
	return w.prune()
}

func (w *Writer) prune() error {
	list, err := os.ReadDir(w.dir)
	if err != nil || w.keep <= 0 {
		return err
	}
	var bad []error
	for _, e := range list {
		day, ok := strings.CutPrefix(strings.TrimSuffix(e.Name(), after), before)
		at, err := time.ParseInLocation(time.DateOnly, day, time.Local)
		if ok && err == nil && w.now().Sub(at) > w.keep+24*time.Hour {
			bad = append(bad, os.Remove(filepath.Join(w.dir, e.Name())))
		}
	}
	return errors.Join(bad...)
}

// Close closes today's file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
