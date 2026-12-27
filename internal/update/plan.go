// Package update finds newer images and installs them: on a schedule, one at a time,
// and back to the old one when the new one isn't healthy.
package update

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/adhocore/gronx"

	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
)

// App is what is known about one app's image.
type App struct {
	Image    string    `json:"image"`  // as it runs now
	New      string    `json:"new"`    // the image to run next, or empty
	Bigger   string    `json:"bigger"` // a version with a higher first number, waiting for an OK
	Seen     time.Time `json:"seen"`
	Digest   string    `json:"digest"`   // of New
	Trouble  string    `json:"trouble"`  // why it can't be looked up
	NoLogin  string    `json:"noLogin"`  // the registry that wants a login
	Failed   string    `json:"failed"`   // a digest that was tried and undone, so it isn't tried again
	Approved string    `json:"approved"` // the image someone asked for
	UseID    string    `json:"-"`        // go back to this very image, which is still here
	Skipped  []string  `json:"skipped"`  // digests, and bigger versions, nobody wants
	Past     []Change  `json:"past"`
	Keeper   string    `json:"keeper"` // the tool that would undo an update, so none goes in by itself
	Database bool      `json:"database"`
	Fixed    bool      `json:"fixed"` // it can't be updated from here
}

// Change is one update that was made.
type Change struct {
	From  string    `json:"from"`
	To    string    `json:"to"`
	OldID string    `json:"oldID"` // the image that was replaced
	At    time.Time `json:"at"`
	Back  bool      `json:"back"`  // it was undone
	Again bool      `json:"again"` // it never got as far as changing anything
	Why   string    `json:"why"`
}

// State is everything remembered. It is saved as one document.
type State struct {
	Apps      map[string]*App // by host/app
	Looked    time.Time
	Installed time.Time // the last scheduled round
	Doing     *Doing
	Old       []OldImage
}

// Doing is an update that is under way, so that a restart can put things right.
type Doing struct {
	Passed   int // health checks the new version passed so far, of Enough
	App      rules.App
	From, To string
	OldID    string
	UseID    string // instead of fetching To
	Since    time.Time
}

// OldImage is one that was replaced, kept for a while.
type OldImage struct {
	Host string
	ID   string
	At   time.Time
}

func key(a rules.App) string { return a.Host + "/" + a.Name }

func appOf(k string) rules.App {
	host, name, _ := strings.Cut(k, "/")
	return rules.App{Host: host, Name: name}
}

// databases are images whose data may not survive going back.
var databases = []string{
	"postgres",
	"postgis",
	"timescaledb",
	"pgvector",
	"mysql",
	"mariadb",
	"percona",
	"mongo",
	"redis",
	"valkey",
	"influxdb",
	"clickhouse",
	"elasticsearch",
	"opensearch",
	"couchdb",
	"cassandra",
	"mssql",
	"neo4j",
	"etcd",
}

// IsDatabase guesses from the image's name.
func IsDatabase(image string) bool {
	name := image[strings.LastIndex(image, "/")+1:]
	name, _, _ = strings.Cut(name, ":")
	return slices.ContainsFunc(databases, func(d string) bool {
		return name == d || strings.HasPrefix(name, d+"-") || strings.HasSuffix(name, "-"+d) || strings.HasSuffix(name, "-"+d+"-server")
	})
}

// next is the image an app should get now, or empty. Something a person asked for goes
// at once; the rest waits for the schedule and its rules.
func (a *App) next(k string, u settings.Updates, scheduled bool, now time.Time) string {
	if a.Fixed {
		return ""
	}
	if a.Approved != "" {
		return a.Approved
	}
	if a.Keeper != "" && u.Apps[k] == "" {
		return ""
	}
	do := cmp.Or(u.Apps[k], u.Do)
	if !scheduled || do != "install" || IsDatabase(a.Image) && !u.Databases {
		return ""
	}
	if u.Major && a.Bigger != "" {
		return a.Bigger
	}
	if a.New == "" || a.Digest == a.Failed || now.Sub(a.Seen) < time.Duration(u.MinAge) {
		return ""
	}
	return a.New
}

// round returns the latest moment, up to now, at which updates were due.
func round(u settings.Updates, zone *time.Location, now time.Time) time.Time {
	now = now.In(zone)
	if u.Install == "cron" {
		at, err := gronx.PrevTickBefore(u.Cron, now, true)
		if err != nil {
			return time.Time{}
		}
		return at
	}
	clock, err := time.Parse("15:04", u.At)
	if err != nil {
		return time.Time{}
	}
	at := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, zone)
	if at.After(now) {
		at = at.AddDate(0, 0, -1)
	}
	switch u.Install {
	case "week":
		for int(at.Weekday()) != u.Day%7 {
			at = at.AddDate(0, 0, -1)
		}
	case "month":
		for at.Day() != min(max(u.Day, 1), 28) {
			at = at.AddDate(0, 0, -1)
		}
	}
	return at
}
