package watch

import (
	"cmp"
	"slices"
	"time"

	"chowkidar/internal/rules"
)

// Shown is one app as it stands now, for people to look at.
type Shown struct {
	App     rules.App
	Record  rules.Record
	Facts   rules.Facts
	Reading rules.Reading
	Check   string // the ID of the check that looks after it, or empty
	Held    string // why it is paused, or empty
}

// Again makes the check of an app due now, or of every app when it has no name, and
// looks at the hosts right away.
func (w *Watcher) Again(a rules.App) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for k, st := range w.apps {
		if a.Name == "" || k == a {
			st.next = time.Time{}
		}
	}
	w.LookNow()
}

// LookNow looks at every host without waiting for its next turn, such as after a change
// of the settings.
func (w *Watcher) LookNow() {
	for _, c := range w.wake {
		select {
		case c <- struct{}{}:
		default: // it is about to look anyway
		}
	}
}

// Snapshot lists every app on every host, also those no check covers.
func (w *Watcher) Snapshot() (apps []Shown, lost map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for a, st := range w.apps {
		apps = append(apps, Shown{App: a, Record: st.record, Facts: st.facts, Reading: st.last, Check: st.check, Held: st.held})
	}
	for host, list := range w.spare {
		for name, in := range list {
			if a := (rules.App{Host: host, Name: name}); w.apps[a] == nil {
				apps = append(apps, Shown{App: a, Facts: in.Facts, Reading: in.Reading})
			}
		}
	}
	slices.SortFunc(apps, func(a, b Shown) int {
		return cmp.Or(cmp.Compare(a.App.Host, b.App.Host), cmp.Compare(a.App.Name, b.App.Name))
	})
	lost = map[string]bool{}
	for h, is := range w.lost {
		lost[h] = is
	}
	return apps, lost
}
