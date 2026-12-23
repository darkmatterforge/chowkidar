package legacy

import (
	"context"

	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

// Import moves the old setup and history into an empty store, all of it or nothing.
func Import(ctx context.Context, dir string, getenv func(string) string, to *store.Store, box *secret.Box) (notes []string, err error) {
	s, notes, err := Setup(dir, getenv, box)
	if err != nil {
		return nil, err
	}
	if p := s.Problems(); len(p) > 0 {
		return nil, settings.Invalid(p)
	}
	doc, err := settings.Seal(s, box)
	if err != nil {
		return nil, err
	}
	m := mover{notes: notes}
	err = to.Adopt(ctx, doc, func(f store.Filler) error {
		moved, broken, err := History(dir, f)
		if broken > 0 {
			m.note("%d of %d lines in the old history couldn't be read and were left out.", broken, moved+broken)
		}
		return err
	})
	return m.notes, err
}
