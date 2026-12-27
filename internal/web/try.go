package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"chowkidar/internal/probe"
	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
)

const tryLimit = 30 * time.Second

// trial is what trying something out gave.
type trial struct {
	OK     bool         `json:"ok"`
	Why    string       `json:"why"`
	Facts  []probe.Fact `json:"facts"`
	Output string       `json:"output"`
}

// tryCheck asks once, as the check in the form would, and saves nothing.
func (s *Server) tryCheck(w http.ResponseWriter, r *http.Request) error {
	var c settings.Check
	if err := read(r, &c); err != nil {
		return err
	}
	if c.Kind == "" {
		return answer(w, s.finds(c))
	}
	ctx, cancel := context.WithTimeout(r.Context(), tryLimit)
	defer cancel()
	set := s.settings.Get()
	c.Off, set.Checks = false, []settings.Check{c}
	a := probe.Ask(ctx, set.Probes()[0].Target, s.parts.Web)
	return answer(w, trial{OK: a.Healthy, Why: a.Why, Facts: a.Facts})
}

// finds lists the containers a check covers now.
func (s *Server) finds(c settings.Check) trial {
	list, _ := s.parts.Watcher.Snapshot()
	found := c.Finds(list)
	if len(found) == 0 {
		return trial{Why: "It finds no containers now."}
	}
	facts := []probe.Fact{{Name: "Containers found", Value: strconv.Itoa(len(found))}}
	for _, a := range found[:min(len(found), 20)] {
		facts = append(facts, probe.Fact{Name: a.App.Name, Value: a.Reading.Why})
	}
	return trial{OK: true, Facts: facts}
}

// tryScript runs a script with DRY_RUN=1, on a container that is there if one is named.
func (s *Server) tryScript(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		target
		Script string
	}
	if err := read(r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), tryLimit)
	defer cancel()
	got, err := s.parts.TryScript(ctx, rules.App{Host: in.Host, Name: in.App}, in.Script)
	if err != nil {
		return answer(w, trial{Why: err.Error(), Output: got.Output})
	}
	return answer(w, trial{OK: got.Code == 0, Why: "It ended with code " + strconv.Itoa(got.Code) + ".", Output: got.Output})
}

func (s *Server) tryAgent(w http.ResponseWriter, r *http.Request) error {
	var a settings.Agent
	if err := read(r, &a); err != nil {
		return err
	}
	set := settings.Settings{Agents: []settings.Agent{a}}
	set.KeepSecrets(s.settings.Get())
	if err := s.parts.Voice.Test(r.Context(), set.Agents[0]); err != nil {
		return answer(w, trial{Why: err.Error()})
	}
	return answer(w, trial{OK: true})
}

func (s *Server) tryHost(w http.ResponseWriter, r *http.Request) error {
	var h settings.Host
	if err := read(r, &h); err != nil {
		return err
	}
	set := settings.Settings{Hosts: []settings.Host{h}}
	set.KeepSecrets(s.settings.Get())
	ctx, cancel := context.WithTimeout(r.Context(), tryLimit)
	defer cancel()
	began := time.Now()
	n, err := s.parts.TryHost(ctx, set.Hosts[0])
	if err != nil {
		return answer(w, trial{Why: err.Error()})
	}
	return answer(
		w,
		trial{
			OK: true,
			Facts: []probe.Fact{
				{Name: "Apps", Value: strconv.Itoa(n)},
				{Name: "Answered in", Value: strconv.FormatInt(time.Since(began).Milliseconds(), 10) + " ms"},
			},
		},
	)
}

func (s *Server) tryRegistry(w http.ResponseWriter, r *http.Request) error {
	var in settings.Registry
	if err := read(r, &in); err != nil {
		return err
	}
	set := settings.Settings{Registries: []settings.Registry{in}}
	set.KeepSecrets(s.settings.Get())
	ctx, cancel := context.WithTimeout(r.Context(), tryLimit)
	defer cancel()
	if err := s.parts.TryRegistry(ctx, set.Registries[0]); err != nil {
		return answer(w, trial{Why: err.Error()})
	}
	return answer(w, trial{OK: true})
}
