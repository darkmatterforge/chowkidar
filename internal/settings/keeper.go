package settings

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"gopkg.in/yaml.v3"

	"chowkidar/internal/secret"
)

// File is where the sealed settings are kept.
type File interface {
	Settings(ctx context.Context) (doc string, version int, err error)
	SaveSettings(ctx context.Context, doc string, version int) error
}

// Invalid means the settings were not saved, and why.
type Invalid []string

func (p Invalid) Error() string { return strings.Join(p, " ") }

// Keeper hands out the current settings and saves changes to them.
type Keeper struct {
	file    File
	box     *secret.Box
	mu      sync.Mutex // one change at a time
	version int
	now     atomic.Pointer[Settings]
}

// Load reads the saved settings. ok is false when there are none yet.
func Load(ctx context.Context, f File, box *secret.Box) (k *Keeper, ok bool, err error) {
	doc, version, err := f.Settings(ctx)
	if err != nil {
		return nil, false, err
	}
	k = &Keeper{file: f, box: box, version: version}
	if version == 0 {
		return k, false, nil
	}
	plain, err := box.Open(doc)
	if err != nil {
		return nil, false, fmt.Errorf("the settings can't be opened: %w", err)
	}
	s := Defaults()
	s.Hosts = nil // the saved list is the whole list
	if err := yaml.Unmarshal([]byte(plain), &s); err != nil {
		return nil, false, fmt.Errorf("the settings can't be read: %w", err)
	}
	s.SignIn.fromOne([]byte(plain))
	s.SignIn.fromGroups([]byte(plain))
	k.now.Store(&s)
	return k, true, nil
}

// Seal turns settings into the document that is saved.
func Seal(s Settings, box *secret.Box) (string, error) {
	raw, err := yaml.Marshal(s)
	if err != nil {
		return "", err
	}
	return box.Seal(string(raw)), nil
}

// Get returns the current settings. Treat them as read-only.
func (k *Keeper) Get() Settings { return *k.now.Load() }

// Version counts the saves, so a form can tell that someone else was first.
func (k *Keeper) Version() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.version
}

// Change applies one change, and saves it only if the result makes sense.
func (k *Keeper) Change(ctx context.Context, change func(*Settings) error) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	next, err := k.copy()
	if err != nil {
		return err
	}
	if err := change(&next); err != nil {
		return err
	}
	if p := next.Problems(); len(p) > 0 {
		return Invalid(p)
	}
	doc, err := Seal(next, k.box)
	if err != nil {
		return err
	}
	if err := k.file.SaveSettings(ctx, doc, k.version); err != nil {
		return err
	}
	k.version++
	saved, err := clone(next) // so empty lists look the same now as after a restart
	k.now.Store(&saved)
	return err
}

// copy gives a change its own lists and maps, so readers never see half of it.
func (k *Keeper) copy() (Settings, error) {
	if cur := k.now.Load(); cur != nil {
		return clone(*cur)
	}
	return Defaults(), nil
}

func clone(s Settings) (out Settings, err error) {
	raw, err := yaml.Marshal(s)
	if err != nil {
		return s, err
	}
	return out, yaml.Unmarshal(raw, &out)
}
