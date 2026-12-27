package rules

import "testing"

func TestOwnerAndPause(t *testing.T) {
	plex, sonarr := App{"tower", "plex"}, App{"tower", "sonarr"}
	any := func(App, Facts) Fit { return Covers }
	media := Check{ID: "m", Name: "Media stack", Match: any}
	own := Check{ID: "p", Name: "Plex", Match: func(a App, _ Facts) Fit {
		if a.Name == "plex" {
			return Own
		}
		return No
	}}
	rest := Check{ID: "r", Name: "The rest", Match: func(App, Facts) Fit { return Rest }}
	paused := func(c Check) Check { c.Paused = true; return c }
	off := func(c Check) Check { c.Off = true; return c }

	for _, tc := range []struct {
		name   string
		checks []Check
		apps   []App
		open   []Window
		app    App
		owner  string
		held   string
	}{
		{"its own check comes first", []Check{media, own}, nil, nil, plex, "p", ""},
		{"a paused check hands nothing on", []Check{media, paused(own)}, nil, nil, plex, "p", "paused with Plex"},
		{"a paused general check holds the apps that rely on it", []Check{paused(media), own}, nil, nil, sonarr, "m", "paused with Media stack"},
		{"but not an app with its own check", []Check{paused(media), own}, nil, nil, plex, "p", ""},
		{"pausing the app beats every check", []Check{media, own}, []App{plex}, nil, plex, "p", "you paused this app"},
		{"the same name on another host carries on", []Check{media}, []App{{"edge", "sonarr"}}, nil, sonarr, "m", ""},
		{"a check turned off hands on", []Check{off(own), media}, nil, nil, plex, "m", ""},
		{"the one for the rest gives way, wherever it stands", []Check{rest, media}, nil, nil, plex, "m", ""},
		{"and takes what is left", []Check{rest, own}, nil, nil, sonarr, "r", ""},
		{"a host window holds everything on it", []Check{own}, nil, []Window{{Name: "Backup", Hosts: []string{"tower"}}}, plex, "p", "maintenance: Backup"},
		{"another host's window doesn't", []Check{own}, nil, []Window{{Name: "Backup", Hosts: []string{"edge"}}}, plex, "p", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := Owner(tc.checks, tc.app, Facts{})
			if !ok || c.ID != tc.owner {
				t.Fatalf("owner=%q, want %q", c.ID, tc.owner)
			}
			if got := HeldBy(tc.app, c, tc.apps, tc.open); got != tc.held {
				t.Errorf("held=%q, want %q", got, tc.held)
			}
		})
	}
	if _, ok := Owner([]Check{off(media)}, plex, Facts{}); ok {
		t.Error("an app no check covers has no owner")
	}
}

func TestOnlySomeWindowsStopAFix(t *testing.T) {
	a := App{Host: "tower", Name: "plex"}
	soft, hard := Window{All: true}, Window{Hosts: []string{"tower"}, Stops: true}
	if StoppedBy(a, Check{}, []Window{soft}) || !StoppedBy(a, Check{}, []Window{soft, hard}) || StoppedBy(App{Host: "edge"}, Check{}, []Window{hard}) {
		t.Error("only a window that asks for it, and covers the app")
	}
}
