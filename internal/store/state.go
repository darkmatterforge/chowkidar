package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// State reads a part's own saved state into out. It says false when there is none.
func (s *Store) State(ctx context.Context, key string, out any) (bool, error) {
	var doc string
	err := s.db.QueryRowContext(ctx, `SELECT doc FROM state WHERE key = ?`, key).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal([]byte(doc), out); err != nil {
		return false, fmt.Errorf("the saved %s: %w", key, err)
	}
	return true, nil
}

// SaveState replaces a part's saved state.
func (s *Store) SaveState(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO state VALUES (?, ?) ON CONFLICT DO UPDATE SET doc = excluded.doc`, key, string(raw))
	return err
}

// Note saves a decision that belongs to no app's record, such as a lost host.
func (s *Store) Note(ctx context.Context, e Entry) error {
	return s.tx(ctx, func(tx *sql.Tx) error { return addDecision(ctx, tx, e) })
}
