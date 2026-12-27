package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"chowkidar/internal/rules"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestMarksJoinIntoSpans(t *testing.T) {
	s, at := open(t), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	mark := func(minute int, m rules.Mood) {
		t.Helper()
		if err := s.Mark(t.Context(), "tower", at.Add(time.Duration(minute)*time.Minute), map[string]rules.Mood{"web": m}, 3*time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	for m := range 10 {
		mark(m, rules.Up)
	}
	mark(10, rules.Down)
	mark(11, rules.Down)
	mark(60, rules.Up) // Chowkidar was off for a while
	mark(61, rules.Up)
	got, err := s.Spans(t.Context(), at)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		from, to int
		mood     rules.Mood
	}{{0, 9, rules.Up}, {9, 11, rules.Down}, {60, 61, rules.Up}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if g := got[i]; g.Mood != w.mood || g.Since.Sub(at) != time.Duration(w.from)*time.Minute ||
			g.Until.Sub(at) != time.Duration(w.to)*time.Minute {
			t.Errorf("span %d: %+v, want %+v", i, g, w)
		}
	}
	if later, _ := s.Spans(t.Context(), at.Add(30*time.Minute)); len(later) != 1 {
		t.Errorf("asked for the last part only: %+v", later)
	}
}

func TestSettingsAreNeverOverwrittenBlindly(t *testing.T) {
	s, ctx := open(t), t.Context()
	if _, v, err := s.Settings(ctx); v != 0 || err != nil {
		t.Fatal(v, err)
	}
	broken := errors.New("broken file")
	err := s.Adopt(ctx, "one", func(f Filler) error {
		return errors.Join(f.Decision(Entry{App: rules.App{Host: "h", Name: "a"}}), broken)
	})
	if all, _ := s.History(ctx, Page{Limit: 9}); !errors.Is(err, broken) || len(all) != 0 {
		t.Fatalf("a failed import must leave nothing: %v %v", err, all)
	}
	if err := s.SaveSettings(ctx, "one", 0); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSettings(ctx, "two", 1); err != nil {
		t.Fatal(err)
	}
	for _, old := range []int{0, 1} {
		if err := s.SaveSettings(ctx, "lost", old); !errors.Is(err, ErrStale) {
			t.Errorf("version %d: %v", old, err)
		}
	}
	if doc, v, _ := s.Settings(ctx); doc != "two" || v != 2 {
		t.Error(doc, v)
	}
}
