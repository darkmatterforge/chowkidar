package web

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
	"chowkidar/internal/tell"
)

const (
	alertsKey = "alerts"
	bellRows  = 300 // decisions to look through for what needs a person
)

// alert is one thing about Chowkidar itself, or about an app that needs a person, for
// the bell on every page.
type alert struct {
	ID   string     `json:"id"`   // the same thing happening again later gets another
	Kind string     `json:"kind"` // which picture it gets
	Bad  bool       `json:"bad"`
	Say  string     `json:"title"`
	More string     `json:"text"`
	At   *time.Time `json:"at"`
	Host string     `json:"host"`
	App  string     `json:"app"`
	Read bool       `json:"read"`
	Page string     `json:"page"` // where to put it right
	// The ID of the agent it is about, which can be paused and resumed from the bell.
	Agent  string `json:"agent"`
	Paused bool   `json:"paused"`
}

// bell is what someone did with the alerts. It is shared by every browser.
type bell struct {
	Gone map[string]time.Time
	Read map[string]time.Time
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request) error {
	list, err := s.findAlerts(r)
	if err != nil {
		return err
	}
	if s.visitor(r).May != settings.MayAll { // agents are part of the settings
		list = slices.DeleteFunc(list, func(a alert) bool { return a.Agent != "" })
	}
	return answer(w, list)
}

func (s *Server) findAlerts(r *http.Request) ([]alert, error) {
	set, did := s.settings.Get(), bell{}
	if _, err := s.file.State(r.Context(), s.bellOf(r), &did); err != nil {
		return nil, err
	}
	var all []alert
	trouble, held := s.parts.Voice.Trouble()
	for _, a := range set.Agents {
		page := "/settings/notifications/" + a.ID
		switch by := a.PausedUntil; {
		case a.Off:
		case by != nil && time.Now().Before(*by):
			all = append(
				all,
				alert{
					ID:     "paused " + a.ID + " " + by.Format(time.RFC3339),
					Kind:   "paused",
					Say:    a.Name + " is paused",
					More:   "No notifications are sent until then.",
					At:     by,
					Page:   page,
					Agent:  a.ID,
					Paused: true,
				},
			)
		case trouble[a.ID] != "":
			all = append(
				all,
				alert{
					ID:     "agent " + a.ID + " " + trouble[a.ID],
					Kind:   "trouble",
					Bad:    true,
					Say:    a.Name + " can’t deliver messages",
					More:   trouble[a.ID],
					Page:   page,
					Agent:  a.ID,
					Paused: held[a.ID],
				},
			)
		}
	}
	if new := s.parts.Newer(); new != nil {
		v := new.Version
		all = append(
			all,
			alert{ID: "release " + v, Kind: "release", Say: "Chowkidar " + v + " is available", More: "Current version: " + s.parts.Version + "."},
		)
	}
	all = append(all, maintained(set, time.Now())...)
	apps, _, _ := s.parts.Updates.Apps()
	private := map[string]bool{}
	for _, a := range apps {
		if a.NoLogin != "" && !private[a.NoLogin] {
			private[a.NoLogin] = true
			all = append(
				all,
				alert{
					ID:   "login " + a.NoLogin,
					Kind: "trouble",
					Say:  "No credentials for " + a.NoLogin,
					More: "Its images can’t be checked for updates.",
					Page: "/settings/registries/new",
				},
			)
		}
	}
	made, err := s.file.History(r.Context(), store.Page{Limit: bellRows})
	if err != nil {
		return nil, err
	}
	all = append(all, needing(made, set)...)
	if at := s.parts.Begins; !at.IsZero() && time.Now().After(at) {
		all = append(
			all,
			alert{
				ID:   "running " + at.Format(time.RFC3339),
				Kind: "running",
				Say:  "Monitoring active",
				More: "Your apps are being monitored.",
				At:   &at,
			},
		)
	}
	shown := []alert{}
	for _, a := range all {
		if _, gone := did.Gone[a.ID]; !gone {
			_, a.Read = did.Read[a.ID]
			shown = append(shown, a)
		}
	}
	slices.SortStableFunc(shown, func(a, b alert) int {
		return cmp.Or(last(a)-last(b), cmp.Compare(age(b), age(a)))
	})
	return shown, nil
}

// maintained tells about windows that open within a day, and that opened or ended in the last two.
func maintained(set settings.Settings, now time.Time) (out []alert) {
	const page = "/settings/maintenance"
	recent := func(at time.Time, ok bool) bool { return ok && now.Sub(at) < 48*time.Hour }
	for _, w := range set.Windows {
		if !w.Active {
			continue
		}
		if at, ok := w.NextOccurrence(now); ok && at.Sub(now) < 24*time.Hour {
			out = append(
				out,
				alert{
					ID:   "window " + w.ID + " next " + at.Format(time.RFC3339),
					Kind: "upcoming",
					Say:  "Upcoming maintenance",
					More: w.Title + " starts in about " + tell.Long(at.Sub(now)) + ".",
					At:   &at,
					Page: page,
				},
			)
		}
		began, known := w.LastOccurrence(now)
		if open := w.IsActive(now); open || recent(began, known) {
			a := alert{
				ID:   "window " + w.ID + " " + now.Format(time.DateOnly),
				Kind: "began",
				Say:  "Maintenance started",
				More: w.Title + " began.",
				Page: page,
			}
			if open {
				a.More = w.Title + " is active. Monitoring and recovery actions are paused."
			}
			if known {
				a.ID, a.At = "window "+w.ID+" began "+began.Format(time.RFC3339), &began
			}
			out = append(out, a)
		}
		if end, over := w.LastEnd(now); recent(end, over) {
			out = append(
				out,
				alert{
					ID:   "window " + w.ID + " ended " + end.Format(time.RFC3339),
					Kind: "ended",
					Say:  "Maintenance ended",
					More: w.Title + " has ended. Monitoring has resumed.",
					At:   &end,
					Page: page,
				},
			)
		}
	}
	return out
}

// last keeps the good news under everything else.
func last(a alert) int {
	if a.Kind == "running" {
		return 1
	}
	return 0
}

func age(a alert) int64 {
	if a.At == nil {
		return 1 << 62 // it is so now
	}
	return a.At.UnixMilli()
}

// needing picks the latest decisions that ask for a person: an app that gave up, a host
// that was lost, an update that went back. made has the newest first.
func needing(made []store.Entry, set settings.Settings) (out []alert) {
	since, told := time.Now().Add(-7*24*time.Hour), map[rules.App]bool{}
	names := map[string]string{}
	for _, h := range set.Hosts {
		names[h.ID] = h.Name
	}
	for _, e := range made {
		if e.At.Before(since) || told[e.App] {
			continue
		}
		a := alert{
			ID:   string(e.Kind) + " " + e.App.Host + "/" + e.App.Name + " " + e.At.Format(time.RFC3339),
			Kind: "trouble",
			More: e.Why,
			At:   &e.At,
			Host: e.App.Host,
			App:  e.App.Name,
		}
		switch {
		case e.Kind == rules.GaveUp:
			a.Kind, a.Bad, a.Say = "failed", true, e.App.Name+" needs attention"
		case e.Kind == rules.WentBack:
			a.Say = e.App.Name + " update rolled back"
		case e.Kind == rules.LostSight && e.App.Name == "":
			a.Kind, a.Bad, a.Say = "failed", true, cmp.Or(names[e.App.Host], e.App.Host)+" is unreachable"
		case e.Kind == rules.Recovered, e.Kind == rules.SeenAgain:
			told[e.App] = true // whatever came before is over
			continue
		default:
			continue
		}
		told[e.App] = true
		out = append(out, a)
	}
	return out
}

// bellOf is where it is kept what someone has read, apart from what others have.
func (s *Server) bellOf(r *http.Request) string {
	if id := s.visitor(r).ID; id != "" {
		return alertsKey + " " + id
	}
	return alertsKey
}

// bell marks alerts read, or takes one away.
func (s *Server) bell(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Gone, Read []string }
	if err := read(r, &in); err != nil {
		return err
	}
	did, now := bell{}, time.Now()
	if _, err := s.file.State(r.Context(), s.bellOf(r), &did); err != nil {
		return err
	}
	put := func(m map[string]time.Time, ids []string) map[string]time.Time {
		if m == nil {
			m = map[string]time.Time{}
		}
		for k, at := range m {
			if now.Sub(at) > 90*24*time.Hour {
				delete(m, k)
			}
		}
		for _, id := range ids {
			m[id] = now
		}
		return m
	}
	did.Gone, did.Read = put(did.Gone, in.Gone), put(did.Read, in.Read)
	if err := s.file.SaveState(r.Context(), s.bellOf(r), did); err != nil {
		return err
	}
	return s.alerts(w, r)
}
