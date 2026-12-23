package rules

import "slices"

// Check is the part of a check that decides who looks after an app.
type Check struct {
	ID     string
	Name   string
	Off    bool
	Paused bool
	Only   bool           // written for a single app
	Match  func(App) bool // which apps it covers
}

// App names a container on a host. The host is part of the name everywhere, so
// two hosts can run an app of the same name.
type App struct {
	Host string
	Name string
}

// Window is a maintenance window that is open now.
type Window struct {
	Name   string
	All    bool
	Hosts  []string
	Checks []string // check IDs
}

// Owner returns the one check that may act on the app: a check written for that
// app alone, or else the first in the list that covers it. Pausing a check does
// not hand its apps to the next one; turning it off does.
func Owner(checks []Check, a App) (Check, bool) {
	covers := func(only bool) func(Check) bool {
		return func(c Check) bool { return !c.Off && c.Only == only && c.Match(a) }
	}
	for _, only := range []bool{true, false} {
		if i := slices.IndexFunc(checks, covers(only)); i >= 0 {
			return checks[i], true
		}
	}
	return Check{}, false
}

// HeldBy says why the app is paused, or returns nothing.
func HeldBy(a App, owner Check, pausedApps []App, open []Window) string {
	switch {
	case slices.Contains(pausedApps, a):
		return "you paused this app"
	case owner.Paused:
		return "paused with " + owner.Name
	}
	for _, w := range open {
		if w.All || slices.Contains(w.Hosts, a.Host) || slices.Contains(w.Checks, owner.ID) {
			return "maintenance: " + w.Name
		}
	}
	return ""
}
