package settings

import (
	"maps"
	"slices"
)

// WatchOnly is the same settings with nothing done by itself: no fix, no installed update
// and no message. A second copy beside the one in charge runs this way, so the two never
// work against each other. What a person presses still happens.
func (s Settings) WatchOnly() Settings {
	s.Checks, s.Agents = slices.Clone(s.Checks), slices.Clone(s.Agents)
	for i := range s.Checks {
		s.Checks[i].Action, s.Checks[i].StartStopped = "", false
	}
	for i := range s.Agents {
		s.Agents[i].Off = true
	}
	if s.Updates.Do == "install" {
		s.Updates.Do = "tell"
	}
	s.Updates.Apps = maps.Clone(s.Updates.Apps)
	for app, do := range s.Updates.Apps {
		if do == "install" {
			s.Updates.Apps[app] = "tell"
		}
	}
	return s
}
