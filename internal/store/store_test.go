package store

import (
	"path/filepath"
	"testing"
	"time"

	"chowkidar/internal/rules"
)

func TestEverythingSurvivesAReopen(t *testing.T) {
	ctx, path := t.Context(), filepath.Join(t.TempDir(), "it's a #test?.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	tower, edge := rules.App{Host: "tower", Name: "web"}, rules.App{Host: "edge", Name: "web"}
	at := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	want := rules.Record{State: rules.Settling, Tries: 2, WaitUntil: at.Add(time.Minute), FailingSince: at}
	for i := range 5 {
		e := Entry{
			At:    at.Add(time.Duration(i) * time.Minute),
			Check: "Media",
			Event: rules.Event{Kind: rules.Fix, Action: "restart", Try: i, Why: "unhealthy", Said: "line one\ntwo"},
		}
		if err := s.Save(ctx, tower, want, []Entry{e}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Save(ctx, edge, rules.Record{State: rules.Healthy}, []Entry{{At: at, Event: rules.Event{Kind: rules.Recovered}}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	got, err := s.Records(ctx)
	if err != nil || len(got) != 2 || got[tower] != want {
		t.Fatalf("records: %+v %v", got, err)
	}
	first, err := s.History(ctx, Page{App: tower, Limit: 2})
	if err != nil || len(first) != 2 || first[0].Try != 4 || first[0].Why != "unhealthy" || first[0].Said != "line one\ntwo" ||
		first[0].App != tower {
		t.Fatalf("history: %+v %v", first, err)
	}
	rest, _ := s.History(ctx, Page{App: tower, Before: first[1].ID, Limit: 10})
	all, _ := s.History(ctx, Page{Limit: 10})
	if len(rest) != 3 || len(all) != 6 {
		t.Errorf("pages: %d then %d, all %d", len(first), len(rest), len(all))
	}
	if n, err := s.Prune(ctx, at.Add(2*time.Minute)); err != nil || n != 3 {
		t.Errorf("pruned %d %v", n, err)
	}
	if err := s.Forget(ctx, edge); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Records(ctx); len(got) != 1 {
		t.Errorf("not forgotten: %v", got)
	}
}

func TestANewerFileIsRefused(t *testing.T) {
	ctx, path := t.Context(), filepath.Join(t.TempDir(), "c.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, err := Open(ctx, path); err == nil {
		t.Error("a file from a newer version must not be touched")
	}
}
