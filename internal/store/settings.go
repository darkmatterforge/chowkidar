package store

import (
	"context"
	"database/sql"
	"errors"
)

// ErrStale means someone else saved the settings first.
var ErrStale = errors.New("the settings were changed somewhere else, load them again")

// Settings returns the saved settings and their version. Version 0 means none yet.
func (s *Store) Settings(ctx context.Context) (doc string, version int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT doc, version FROM settings`).Scan(&doc, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	return doc, version, err
}

// SaveSettings replaces the settings, if they are still at the version that was read.
func (s *Store) SaveSettings(ctx context.Context, doc string, version int) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return saveSettings(ctx, tx, doc, version) })
}

func saveSettings(ctx context.Context, tx *sql.Tx, doc string, version int) error {
	q, args := `UPDATE settings SET doc = ?, version = version + 1 WHERE version = ?`, []any{doc, version}
	if version == 0 {
		q, args = `INSERT INTO settings VALUES (1, 1, ?) ON CONFLICT DO NOTHING`, []any{doc}
	}
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrStale)
	}
	return nil
}

// Filler takes in history from somewhere else.
type Filler struct {
	Decision func(Entry) error
	Span     func(Span) error
}

// Adopt saves the first settings together with the history that belongs to them.
// It all lands or none of it does, so a broken import can simply be run again.
func (s *Store) Adopt(ctx context.Context, doc string, fill func(Filler) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if err := saveSettings(ctx, tx, doc, 0); err != nil {
			return err
		}
		return fill(Filler{
			Decision: func(e Entry) error { return addDecision(ctx, tx, e) },
			Span:     func(sp Span) error { return addSpan(ctx, tx, sp) },
		})
	})
}
