package legacy

import (
	"crypto/sha256"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
	"chowkidar/internal/store"
)

// testdata/setup was written by version 0.5.23's own code, sealed with this passphrase.
const passphrase = "a passphrase"

func noEnv(string) string { return "" }

func box(t *testing.T, key string) *secret.Box {
	t.Helper()
	b, err := secret.NewBox(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fingerprint(t *testing.T, dir string) (sum [32]byte) {
	t.Helper()
	h := sha256.New()
	err := fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(dir, p))
		h.Write([]byte(p))
		h.Write(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return [32]byte(h.Sum(nil))
}

func TestImportBringsEverythingAcross(t *testing.T) {
	const dir = "testdata/setup"
	before := fingerprint(t, dir)
	file, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	b := box(t, passphrase)
	if !Found(dir, func(string) string { return "" }) {
		t.Fatal("the old setup was not noticed")
	}
	notes, err := Import(t.Context(), dir, noEnv, file, b)
	if err != nil {
		t.Fatal(err)
	}
	if fingerprint(t, dir) != before {
		t.Error("the old files must never change")
	}
	k, ok, err := settings.Load(t.Context(), file, b)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	s := k.Get()

	minute := settings.Span(time.Minute)
	eq := func(what string, got, want any) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	eq("web address", s.Server.WebAddress, "https://chowkidar.example.com")
	eq("name", s.Server.Name, "tower")
	eq("fixes at once", s.Server.SideBySide, 4)
	eq("start delay", s.Server.StartDelay, 20*settings.Span(time.Second))
	eq("schedule zone", s.Server.ScheduleZone, "Pacific/Auckland")
	eq("graph", s.Look.Graph, "grid")
	eq("theme", s.Look.Theme, "dark")
	eq("logs kept", s.Data.KeepLogs, 14*24*60*minute)
	eq("user", s.SignIn.People[0].Name, "admin")
	eq("may", s.SignIn.May(s.SignIn.People[0], nil), settings.MayAll)
	eq("password", strings.HasPrefix(s.SignIn.People[0].Hash, "$2a$10$"), true)

	tg, mail := s.Agents[0], s.Agents[1]
	eq("token", tg.Details["bottoken"].Reveal(), "123:hunter2")
	eq("every check", tg.EveryCheck, true)
	eq("burst", tg.BurstLimit, 5)
	eq("burst window", tg.BurstWindow, 10*minute)
	eq("daily", tg.DailyLimit, 50)
	eq("at the limit", tg.DropQuietly && tg.PauseOnFull, true)
	eq("wording", tg.Wording["unhealthyDetected"], settings.Words{Title: "Ill", Text: "{{NAME}} is ill"})
	eq("mail off", mail.Off, true)
	eq("mail password", mail.Details["password"].Reveal(), "hunter2")
	eq("start message", s.Messages.SayStart && s.Messages.StartTell[0] == "tg", true)

	edge := s.Hosts[1]
	eq("hosts", len(s.Hosts), 2)
	eq("edge", edge.Name+" "+edge.Address, "Edge https://edge:2376")
	eq("edge certificates", edge.CA.Reveal()+edge.Cert.Reveal()+edge.Key.Reveal(), "CA-PEMCERT-PEMKEY-hunter2")
	eq("edge offline after", edge.OfflineAfter, 30*minute)
	eq("edge text", edge.DownText, "gone")

	media, only, scripted := s.Checks[0], s.Checks[1], s.Checks[2]
	eq("names", strings.Join(media.Match.Names, "|"), "plex|sonarr")
	eq("group", media.Group, "Media")
	eq("tries", media.MaxTries, 3)
	eq("wait", media.Wait, 2*minute)
	eq("time limit", media.Timeout, 45*settings.Span(time.Second))
	eq("good checks", media.GoodChecks, 5)
	eq("starts stopped", media.StartStopped, true)
	eq("tells", strings.Join(media.Tell, "|"), "tg")
	eq("only tell", only.Action, "")
	eq("only on", only.Hosts[0], "docker-host-1")
	eq("no wait meant the interval", only.Wait, minute/2)
	eq("off", scripted.Off, true)
	eq("script", scripted.Action+" "+scripted.Script+" "+scripted.HealthScript, "script echo hi exit 0")
	eq("time to give up", scripted.GiveUpAfter, 90*minute)
	eq("window", s.Windows[0].Title, "Backup")
	eq("scripts", s.Scripts[0].Path, "/config/scripts/heal.sh")

	for _, want := range []string{"one message for each problem", "Media was sent to an agent that no longer exists", "1 of 10 lines"} {
		if !strings.Contains(strings.Join(notes, "\n"), want) {
			t.Errorf("no note about %q in %q", want, notes)
		}
	}

	plex := rules.App{Host: settings.Local, Name: "plex"}
	made, _ := file.History(t.Context(), store.Page{App: plex, Limit: 9})
	if len(made) != 3 || made[0].Kind != rules.Recovered || made[1].Why != "the action failed: timeout" || made[2].Action != "restart" {
		t.Errorf("history: %+v", made)
	}
	spans, _ := file.Spans(t.Context(), time.Time{})
	var got []string
	for _, sp := range spans {
		got = append(
			got,
			sp.App.Name+" "+sp.Since.Format(
				"15:04",
			)+"-"+sp.Until.Format(
				"15:04",
			)+" "+map[rules.Mood]string{rules.Up: "up", rules.Down: "down"}[sp.Mood],
		)
	}
	if want := "plex 00:00-00:01 up,plex 00:01-00:04 down,plex 00:04-00:06 up,plex 09:00-09:00 up,sonarr 09:01-09:01 down"; strings.Join(
		got,
		",",
	) != want {
		t.Errorf("uptime:\n%s\nwant\n%s", strings.Join(got, ","), want)
	}

	if _, err := Import(t.Context(), dir, noEnv, file, b); err == nil {
		t.Error("a second import must not run over the first")
	}
}

func TestWrongKeyKeepsTheRest(t *testing.T) {
	s, notes, err := Setup("testdata/setup", noEnv, box(t, "another"))
	if err != nil || len(s.Checks) != 3 || s.Agents[0].Details["bottoken"] != "" ||
		!strings.Contains(strings.Join(notes, " "), "Telegram ops's bottoken couldn't be decrypted") {
		t.Errorf("%v %v", err, notes)
	}
	if p := s.Problems(); len(p) > 0 {
		t.Error(p)
	}
}

func TestVariablesAndOldFilters(t *testing.T) {
	env := map[string]string{
		"CONTAINER_NAME":    "web,api",
		"ACTION":            "start",
		"WORKER_COUNT":      "6",
		"LOG_TO_FILE":       "false",
		"EXTERNAL_HOSTNAME": "2024",
	}
	s, _, err := Setup(t.TempDir(), func(k string) string { return env[k] }, box(t, passphrase))
	if err != nil {
		t.Fatal(err)
	}
	if s.Server.SideBySide != 6 || s.Data.LogToFile || s.Server.Name != "2024" || len(s.Checks) != 1 || s.Checks[0].Action != "start" ||
		len(s.Checks[0].Match.Names) != 2 {
		t.Errorf("%+v", s)
	}
	if p := s.Problems(); len(p) > 0 {
		t.Error(p)
	}
}

func TestBrokenSetups(t *testing.T) {
	write := func(name, text string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	if _, _, err := Setup(write("jobs.yaml", "jobs: [oops"), noEnv, box(t, passphrase)); err == nil ||
		!strings.Contains(err.Error(), "jobs.yaml") {
		t.Errorf("a damaged file must be named: %v", err)
	}
	s, notes, err := Setup(
		write(
			"rules.yaml",
			"rules:\n- {id: r1, name: Lost, enabled: true, action: run-script, containerNameFilter: web, dockerHostID: gone}",
		),
		noEnv,
		box(t, passphrase),
	)
	if err != nil || len(s.Checks) != 1 || !s.Checks[0].Off || len(notes) == 0 || len(s.Problems()) > 0 {
		t.Errorf("%+v %v %v", s.Checks, notes, err)
	}
}
