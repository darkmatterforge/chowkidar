package rules

import "slices"

// Facts are what a check can match a container by, beside its name.
type Facts struct {
	ID     string // the container's own ID
	Image  string
	Labels map[string]string
	Env    []string
	Keeper string   // another tool that sets its version, such as Argo CD, or empty
	Cannot []string // actions its host can't do to it, or doesn't let Chowkidar do
}

// The actions a host can do to an app.
const (
	Restart = "restart"
	Start   = "start"
	Stop    = "stop"
	Update  = "update"
)

// Fit says how closely a check covers an app.
type Fit int

const (
	No     Fit = iota
	Rest       // only when no other check does
	Covers     // one of several
	Own        // written for this app alone
)

// Check is the part of a check that decides who looks after an app.
type Check struct {
	ID     string
	Name   string
	Off    bool
	Paused bool
	Match  func(App, Facts) Fit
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
	Stops  bool     // a fix that is running when it opens is stopped too
}

// Owner returns the one check that may act on the app: a check written for that
// app alone, or else the first in the list that covers it, or else one for whatever is left. Pausing a check does
// not hand its apps to the next one; turning it off does.
func Owner(checks []Check, a App, f Facts) (Check, bool) {
	first, rest := -1, -1
	for i, c := range checks {
		if c.Off {
			continue
		}
		switch c.Match(a, f) {
		case Own:
			return c, true
		case Covers:
			if first < 0 {
				first = i
			}
		case Rest:
			if rest < 0 {
				rest = i
			}
		}
	}
	if first < 0 {
		first = rest
	}
	if first < 0 {
		return Check{}, false
	}
	return checks[first], true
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
		if w.covers(a, owner) {
			return "maintenance: " + w.Name
		}
	}
	return ""
}

func (w Window) covers(a App, owner Check) bool {
	return w.All || slices.Contains(w.Hosts, a.Host) || slices.Contains(w.Checks, owner.ID)
}

// StoppedBy says whether a window that is open wants running fixes of the app stopped.
func StoppedBy(a App, owner Check, open []Window) bool {
	return slices.ContainsFunc(open, func(w Window) bool { return w.Stops && w.covers(a, owner) })
}
