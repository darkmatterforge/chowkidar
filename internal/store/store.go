// Package store keeps what Chowkidar must remember in one SQLite file: each app's
// record, and every decision made about it.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the database driver

	"chowkidar/internal/rules"
)

// steps build the database. Each runs once, in order; add to the end, never edit.
var steps = []string{
	`CREATE TABLE app (host TEXT NOT NULL, name TEXT NOT NULL, record TEXT NOT NULL, PRIMARY KEY (host, name)) WITHOUT ROWID;
	 CREATE TABLE decision (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, host TEXT NOT NULL, app TEXT NOT NULL,
	   chk TEXT NOT NULL, kind TEXT NOT NULL, action TEXT NOT NULL, try INTEGER NOT NULL, why TEXT NOT NULL);
	 CREATE INDEX decision_app ON decision (host, app, id);
	 CREATE INDEX decision_at ON decision (at);
	 CREATE TABLE span (host TEXT NOT NULL, app TEXT NOT NULL, since INTEGER NOT NULL, until INTEGER NOT NULL, mood INTEGER NOT NULL,
	   PRIMARY KEY (host, app, since)) WITHOUT ROWID;
	 CREATE TABLE state (key TEXT PRIMARY KEY, doc TEXT NOT NULL) WITHOUT ROWID;
	 CREATE TABLE settings (id INTEGER PRIMARY KEY CHECK (id = 1), version INTEGER NOT NULL, doc TEXT NOT NULL);`,
	`CREATE TABLE metric (host TEXT NOT NULL, app TEXT NOT NULL, at INTEGER NOT NULL, first REAL NOT NULL, second REAL NOT NULL,
	   PRIMARY KEY (host, app, at)) WITHOUT ROWID;`,
	`ALTER TABLE decision ADD COLUMN said TEXT NOT NULL DEFAULT ''`,
}

// Entry is one decision, as history and logs show it.
type Entry struct {
	ID    int64
	At    time.Time
	App   rules.App
	Check string
	rules.Event
}

// Store is safe for use from many goroutines.
type Store struct{ db *sql.DB }

// Open opens the file, making or upgrading it as needed.
func Open(ctx context.Context, path string) (*Store, error) {
	opts := url.Values{"_pragma": {"journal_mode(WAL)", "synchronous(NORMAL)", "busy_timeout(5000)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: path}).EscapedPath()+"?"+opts.Encode())
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	s := &Store{db}
	if err := s.upgrade(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("prepare %s: %w", path, err), db.Close())
	}
	return s, nil
}

// Close closes the file.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) upgrade(ctx context.Context) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var done int
		if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&done); err != nil {
			return err
		}
		if done > len(steps) {
			return fmt.Errorf("made by a newer Chowkidar (step %d, this one knows %d)", done, len(steps))
		}
		for _, step := range steps[done:] {
			if _, err := tx.ExecContext(ctx, step); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, len(steps)))
		return err
	})
}

func (s *Store) tx(ctx context.Context, do func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := do(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// Records returns every app's record.
func (s *Store) Records(ctx context.Context) (map[rules.App]rules.Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT host, name, record FROM app`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[rules.App]rules.Record{}
	for rows.Next() {
		var a rules.App
		var raw string
		if err := rows.Scan(&a.Host, &a.Name, &raw); err != nil {
			return nil, err
		}
		var r rules.Record
		if err := json.Unmarshal([]byte(raw), &r); err != nil {
			return nil, fmt.Errorf("record of %s on %s: %w", a.Name, a.Host, err)
		}
		out[a] = r
	}
	return out, rows.Err()
}

const putRecord = `INSERT INTO app VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET record = excluded.record`

// Save writes an app's record and the decisions that led to it, together or not at all.
func (s *Store) Save(ctx context.Context, a rules.App, r rules.Record, made []Entry) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, putRecord, a.Host, a.Name, string(raw)); err != nil {
			return err
		}
		for _, e := range made {
			e.App = a
			if err := addDecision(ctx, tx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

func addDecision(ctx context.Context, tx *sql.Tx, e Entry) error {
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO decision (at, host, app, chk, kind, action, try, why, said) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.At.UnixMilli(),
		e.App.Host,
		e.App.Name,
		e.Check,
		string(e.Kind),
		e.Action,
		e.Try,
		e.Why,
		e.Said,
	)
	return err
}

// Forget drops the record of an app that no longer exists. Its history stays.
func (s *Store) Forget(ctx context.Context, a rules.App) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM app WHERE host = ? AND name = ?`, a.Host, a.Name)
	return err
}

// Page asks for decisions, newest first.
type Page struct {
	App    rules.App // empty: every app
	Before int64     // the last ID of the page before, or 0
	Limit  int
}

// History returns one page of decisions.
func (s *Store) History(ctx context.Context, p Page) ([]Entry, error) {
	var where []string
	var args []any
	if p.App != (rules.App{}) {
		where, args = append(where, `host = ? AND app = ?`), append(args, p.App.Host, p.App.Name)
	}
	if p.Before > 0 {
		where, args = append(where, `id < ?`), append(args, p.Before)
	}
	q := `SELECT id, at, host, app, chk, kind, action, try, why, said FROM decision`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, ` AND `)
	}
	rows, err := s.db.QueryContext(ctx, q+` ORDER BY id DESC LIMIT ?`, append(args, p.Limit)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Entry
	for rows.Next() {
		var e Entry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.App.Host, &e.App.Name, &e.Check, &e.Kind, &e.Action, &e.Try, &e.Why, &e.Said); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// Prune removes decisions and uptime older than the given time, and says how many decisions went.
func (s *Store) Prune(ctx context.Context, before time.Time) (int64, error) {
	var gone int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		for _, old := range []string{`DELETE FROM span WHERE until < ?`, `DELETE FROM metric WHERE at < ?`} {
			if _, err := tx.ExecContext(ctx, old, before.UnixMilli()); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM decision WHERE at < ?`, before.UnixMilli())
		if err != nil {
			return err
		}
		gone, err = res.RowsAffected()
		return err
	})
	return gone, err
}

// Copy writes everything to a new file, complete at one moment.
func (s *Store) Copy(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}
