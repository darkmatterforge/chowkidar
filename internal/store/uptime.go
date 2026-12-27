package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"chowkidar/internal/rules"
)

// Span is a stretch of time an app spent in one mood. Time in no span was not
// measured, such as while Chowkidar itself was off.
type Span struct {
	App   rules.App
	Since time.Time
	Until time.Time
	Mood  rules.Mood
}

// Mark records the mood of a host's apps now. Marks closer together than gap join
// up into one span; a longer silence leaves a hole.
func (s *Store) Mark(ctx context.Context, host string, now time.Time, moods map[string]rules.Mood, gap time.Duration) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for name, mood := range moods {
			if err := mark(ctx, tx, host, name, mood, now, gap); err != nil {
				return err
			}
		}
		return nil
	})
}

func mark(ctx context.Context, tx *sql.Tx, host, name string, mood rules.Mood, now time.Time, gap time.Duration) error {
	var since, until int64
	var was rules.Mood
	err := tx.QueryRowContext(ctx, `SELECT since, until, mood FROM span WHERE host = ? AND app = ? ORDER BY since DESC LIMIT 1`, host, name).
		Scan(&since, &until, &was)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	at := now.UnixMilli()
	joined := err == nil && until >= at-gap.Milliseconds()
	if joined && was == mood {
		_, err = tx.ExecContext(ctx, `UPDATE span SET until = ? WHERE host = ? AND app = ? AND since = ?`, at, host, name, since)
		return err
	}
	start := at
	if joined {
		start = until
	}
	return addSpan(ctx, tx, Span{App: rules.App{Host: host, Name: name}, Since: time.UnixMilli(start), Until: now, Mood: mood})
}

func addSpan(ctx context.Context, tx *sql.Tx, s Span) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO span (host, app, since, until, mood) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET until = excluded.until, mood = excluded.mood`,
		s.App.Host, s.App.Name, s.Since.UnixMilli(), s.Until.UnixMilli(), s.Mood)
	return err
}

// Spans returns every span that touches the time since the given moment, oldest first.
func (s *Store) Spans(ctx context.Context, since time.Time) ([]Span, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT host, app, since, until, mood FROM span WHERE until >= ? ORDER BY host, app, since`,
		since.UnixMilli(),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Span
	for rows.Next() {
		var sp Span
		var from, to int64
		if err := rows.Scan(&sp.App.Host, &sp.App.Name, &from, &to, &sp.Mood); err != nil {
			return nil, err
		}
		sp.Since, sp.Until = time.UnixMilli(from).UTC(), time.UnixMilli(to).UTC()
		out = append(out, sp)
	}
	return out, rows.Err()
}
