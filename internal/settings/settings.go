// Package settings holds everything a person can set, its defaults, and what is
// wrong with it in plain words.
package settings

import (
	"slices"
	"strings"
	"time"

	"chowkidar/internal/maintenance"
	"chowkidar/internal/secret"
)

// Span is a length of time, written like 30s or 5m.
type Span time.Duration

// MarshalText writes 5m0s style text.
func (s Span) MarshalText() ([]byte, error) { return []byte(time.Duration(s).String()), nil }

// UnmarshalText reads it back.
func (s *Span) UnmarshalText(b []byte) error {
	d, err := time.ParseDuration(string(b))
	*s = Span(d)
	return err
}

// Settings is the whole of it, saved sealed as one document.
type Settings struct {
	Server     Server               `json:"server"`
	Look       Look                 `json:"look"`
	SignIn     SignIn               `json:"signIn"`
	Hosts      []Host               `json:"hosts"`
	Checks     []Check              `json:"checks"`
	NewChecks  Starts               `json:"newChecks"`
	Groups     Groups               `json:"groups"`
	PausedApps []App                `json:"pausedApps"`
	Scripts    []Script             `json:"scripts"`
	Logins     []Login              `json:"logins"`
	Agents     []Agent              `json:"agents"`
	Messages   Messages             `json:"messages"`
	Windows    []maintenance.Window `json:"windows"`
	Registries []Registry           `json:"registries"`
	Updates    Updates              `json:"updates"`
	Data       Data                 `json:"data"`
}

// App names a container on a host, by host ID.
type App struct {
	Host string `json:"host"`
	Name string `json:"name"`
}

// Server is about this Chowkidar itself.
type Server struct {
	WebAddress   string `json:"webAddress"`
	Name         string `json:"name"`         // used in messages
	ScheduleZone string `json:"scheduleZone"` // empty: UTC, until a browser says where its person is
	StartDelay   Span   `json:"startDelay"`
	SideBySide   int    `json:"sideBySide"` // fixes at once
	WebTimeout   Span   `json:"webTimeout"`
	IdleConns    int    `json:"idleConns"`
	IdlePerHost  int    `json:"idlePerHost"`
	IdleFor      Span   `json:"idleFor"`
}

// Look is what the dashboard looks like when it opens.
type Look struct {
	Graph        string `json:"graph"` // cards, table, grid
	Theme        string `json:"theme"` // auto, light, dark
	Period       string `json:"period"`
	GroupBy      string `json:"groupBy"`
	OpenHealthy  bool   `json:"openHealthy"`
	RefreshEvery Span   `json:"refreshEvery"`
	Zone         string `json:"zone"`  // empty: the viewer's own
	Plain        bool   `json:"plain"` // no picture behind the pages
}

// SignIn guards the web page.
type SignIn struct {
	Off  bool        `json:"off"`
	User string      `json:"user"`
	Hash secret.Text `json:"-"` // bcrypt
	SSO  SSO         `json:"sso"`
	Keys []Key       `json:"keys"`
}

// SSO is signing in through a person's own sign-in server, over OpenID Connect.
type SSO struct {
	On       bool        `json:"on"`
	Name     string      `json:"name"` // on the button
	Issuer   string      `json:"issuer"`
	ClientID string      `json:"clientID"`
	Secret   secret.Text `json:"secret"`
	Everyone bool        `json:"everyone"` // whoever the server lets through
	People   []string    `json:"people"`   // else these names, addresses or groups
}

// Allows says whether someone known by any of these names may enter.
func (s SSO) Allows(is []string) bool {
	return s.On && (s.Everyone || slices.ContainsFunc(s.People, func(p string) bool {
		return slices.ContainsFunc(is, func(i string) bool { return i != "" && strings.EqualFold(strings.TrimSpace(p), i) })
	}))
}

// Key lets a script or another app in, without a sign-in.
type Key struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	May  string    `json:"may"` // look, or act as well
	Made time.Time `json:"made"`
	Hash string    `json:"-"`
}

// What a key may do.
const (
	MayLook = "look"
	MayAct  = "act"
)

// The kinds of host. Docker's has no name, because it came first.
const (
	Docker     = ""
	Kubernetes = "kubernetes"
)

// Host is a Docker host or a Kubernetes cluster.
type Host struct {
	ID           string      `json:"id"`
	Kind         string      `json:"kind"`
	Name         string      `json:"name"`
	Off          bool        `json:"off"`
	Address      string      `json:"address"`
	CA           secret.Text `json:"ca"`
	Cert         secret.Text `json:"cert"`
	Key          secret.Text `json:"key"`
	SkipVerify   bool        `json:"skipVerify"`
	Token        secret.Text `json:"token"`      // for Kubernetes, as are the next three
	Namespaces   []string    `json:"namespaces"` // empty: all of them
	HandsOff     bool        `json:"handsOff"`   // checks only tell, and never fix
	TakeOver     bool        `json:"takeOver"`   // install updates also where another tool sets the version
	LookEvery    Span        `json:"lookEvery"`
	LookTimeout  Span        `json:"lookTimeout"`
	OfflineAfter Span        `json:"offlineAfter"`
	Tell         []string    `json:"tell"` // agent IDs; empty: whoever its checks tell
	DownText     string      `json:"downText"`
	BackText     string      `json:"backText"`
}

// Check says what to watch and what to do about it.
type Check struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"`   // empty: containers; else one of probe.Kinds
	Target       Target   `json:"target"` // for every other kind
	Off          bool     `json:"off"`
	Paused       bool     `json:"paused"`
	Group        string   `json:"group"`
	Hosts        []string `json:"hosts"` // empty: every host
	Match        Match    `json:"match"`
	HealthScript string   `json:"healthScript"` // empty: Docker's own health
	MemoryBelow  int      `json:"memoryBelow"`  // percent of its limit; 0: any
	Action       string   `json:"action"`       // restart, start, stop, script, or empty to only tell
	Script       string   `json:"script"`
	FixApp       App      `json:"fixApp"` // the container to restart when something outside Docker fails
	Tell         []string `json:"tell"`
	Every        Span     `json:"every"`
	BadChecks    int      `json:"badChecks"`
	GoodChecks   int      `json:"goodChecks"`
	MaxTries     int      `json:"maxTries"`
	GiveUpAfter  Span     `json:"giveUpAfter"`
	Wait         Span     `json:"wait"`
	Timeout      Span     `json:"timeout"`
	ForgetAfter  Span     `json:"forgetAfter"`
	StuckAfter   Span     `json:"stuckAfter"`
	StartStopped bool     `json:"startStopped"`
}

// Starts are the timings the form for a new check begins with.
type Starts struct {
	Every       Span `json:"every"`
	BadChecks   int  `json:"badChecks"`
	GoodChecks  int  `json:"goodChecks"`
	MaxTries    int  `json:"maxTries"`
	Wait        Span `json:"wait"`
	Timeout     Span `json:"timeout"`
	ForgetAfter Span `json:"forgetAfter"`
}

// Target is what a check outside Docker looks at.
type Target struct {
	Address    string            `json:"address"`
	Port       string            `json:"port"`
	Method     string            `json:"method"`
	Login      string            `json:"login"` // a saved login's ID
	TLS        string            `json:"tls"`
	SkipVerify bool              `json:"skipVerify"`
	Database   string            `json:"database"`
	Query      string            `json:"query"`
	Record     string            `json:"record"`
	Server     string            `json:"server"`
	Script     string            `json:"script"`
	Expect     map[string]string `json:"expect"` // the rules that are on
	Beat       secret.Text       `json:"-"`      // the secret part of a heartbeat's address
}

// Login is a username and password that checks share.
type Login struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	User     string      `json:"user"`
	Password secret.Text `json:"password"` // or a token, when there is no user
}

// Match picks containers. Every part that is filled in must fit.
type Match struct {
	Names []string `json:"names"` // part of the name; any of them
	Label string   `json:"label"` // part of key=value
	Env   string   `json:"env"`   // part of NAME=value
	Rest  bool     `json:"rest"`  // every app no other check covers
}

// Groups gathers apps on the dashboard. What is placed here wins over any label.
type Groups struct {
	By     string            `json:"by"` // label, word or none, for an app nobody placed
	Order  []string          `json:"order"`
	Placed map[string]string `json:"placed"` // host/app to group
}

// Script is a file that checks and fixes may run.
type Script struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Off  bool   `json:"off"`
}

// Agent is somewhere messages go.
type Agent struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Service     string                 `json:"service"`
	Details     map[string]secret.Text `json:"details"`
	Off         bool                   `json:"off"`
	EveryCheck  bool                   `json:"everyCheck"`
	Level       Level                  `json:"level"` // empty: as in Messages
	BurstLimit  int                    `json:"burstLimit"`
	BurstWindow Span                   `json:"burstWindow"`
	DailyLimit  int                    `json:"dailyLimit"`
	DropQuietly bool                   `json:"dropQuietly"` // at a limit, instead of pausing
	PauseOnFull bool                   `json:"pauseOnFull"` // when the service says it had too many
	PausedUntil *time.Time             `json:"pausedUntil"`
	Wording     map[string]Words       `json:"wording"`
}

// Words are a person's own title and text for one kind of message.
type Words struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Level is how much someone wants to hear.
type Level string

const (
	OnlyWhenNeeded Level = "needed"
	EveryProblem   Level = "problems"
	Everything     Level = "everything"
	SummaryOnly    Level = "summary" // for an agent, never for all
)

// Messages are the rules shared by all agents.
type Messages struct {
	Level       Level    `json:"level"`
	Quiet       bool     `json:"quiet"`
	QuietFrom   string   `json:"quietFrom"`
	QuietTo     string   `json:"quietTo"`
	Summary     bool     `json:"summary"`
	SummaryAt   string   `json:"summaryAt"`
	Separate    bool     `json:"separate"` // one message per app even when a host goes down
	WaitFirst   Span     `json:"waitFirst"`
	RemindEvery Span     `json:"remindEvery"`
	SayStart    bool     `json:"sayStart"`
	StartTell   []string `json:"startTell"` // empty: every agent
}

// Registry is a place images come from that needs a login.
type Registry struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Address    string      `json:"address"`
	User       string      `json:"user"`
	Password   secret.Text `json:"password"`
	SkipVerify bool        `json:"skipVerify"`
}

// Updates is how newer images are found and installed.
type Updates struct {
	LookEvery  Span              `json:"lookEvery"` // 0: only when asked
	Do         string            `json:"do"`        // install, ask, tell
	Install    string            `json:"install"`   // day, week, month, cron
	At         string            `json:"at"`
	Day        int               `json:"day"` // of the week from Sunday 0, or of the month
	Cron       string            `json:"cron"`
	Databases  bool              `json:"databases"`
	Major      bool              `json:"major"`
	SameTag    bool              `json:"sameTag"`
	MinAge     Span              `json:"minAge"`
	KeepBroken bool              `json:"keepBroken"` // don't go back from an unhealthy one
	KeepOld    Span              `json:"keepOld"`
	Apps       map[string]string `json:"apps"` // host/app to install, ask, tell or ignore
}

// Data is how long things are kept.
type Data struct {
	KeepHistory Span   `json:"keepHistory"`
	LogLevel    string `json:"logLevel"`
	LogToFile   bool   `json:"logToFile"`
	KeepLogs    Span   `json:"keepLogs"`
}

const day = Span(24 * time.Hour)

// IDs of the two places that are always there.
const (
	Local   = "local"   // the machine Chowkidar runs on
	Outside = "outside" // everything that isn't in Docker

	// LocalName is what the first host is called until Docker says its real name.
	LocalName = "Local Docker"
)

// Defaults are the settings of a new install.
func Defaults() Settings {
	c := NewCheck("", "")
	return Settings{
		NewChecks: Starts{Every: c.Every, BadChecks: c.BadChecks, GoodChecks: c.GoodChecks, MaxTries: c.MaxTries, Wait: c.Wait, Timeout: c.Timeout, ForgetAfter: c.ForgetAfter},
		Server:    Server{SideBySide: 2, WebTimeout: Span(15 * time.Second), IdleConns: 20, IdlePerHost: 10, IdleFor: Span(90 * time.Second)},
		Look:      Look{Graph: "cards", Theme: "auto", Period: "7d", GroupBy: "app", RefreshEvery: Span(30 * time.Second)},
		Hosts:     []Host{NewHost(Local, LocalName, "/var/run/docker.sock")},
		Groups:    Groups{By: "label"},
		Messages:  Messages{Level: OnlyWhenNeeded, Quiet: true, QuietFrom: "22:00", QuietTo: "07:00", Summary: true, SummaryAt: "08:00", WaitFirst: Span(30 * time.Second), RemindEvery: Span(4 * time.Hour)},
		Updates:   Updates{LookEvery: Span(4 * time.Hour), Do: "install", Install: "day", At: "03:00", MinAge: 3 * day, KeepOld: 7 * day},
		Data:      Data{KeepHistory: 90 * day, LogLevel: "info", LogToFile: true, KeepLogs: 7 * day},
	}
}

// OwnCluster is the Kubernetes cluster that Chowkidar itself runs in, which needs no
// address or token. A look there is a bigger question than to Docker, so it is asked less.
func OwnCluster() Host {
	h := NewHost(Local, "Kubernetes", "")
	h.Kind, h.HandsOff, h.LookEvery, h.LookTimeout = Kubernetes, true, Span(30*time.Second), Span(15*time.Second)
	return h
}

// NewHost returns a host with the default timings.
func NewHost(id, name, address string) Host {
	return Host{ID: id, Name: name, Address: address, LookEvery: Span(10 * time.Second), LookTimeout: Span(5 * time.Second), OfflineAfter: Span(30 * time.Second)}
}

// NewCheck returns a check with the default timings.
func NewCheck(id, name string) Check {
	return Check{
		ID: id, Name: name, Action: "restart", Every: Span(time.Minute), BadChecks: 3, GoodChecks: 3, MaxTries: 3,
		Wait: Span(time.Minute), Timeout: Span(20 * time.Second), ForgetAfter: Span(30 * time.Minute), StuckAfter: Span(5 * time.Minute),
	}
}
