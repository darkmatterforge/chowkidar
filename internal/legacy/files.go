// Package legacy brings the setup and history of Chowkidar 0.x into version 1.0. It
// only reads the old files and never changes them, so going back stays possible.
package legacy

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"chowkidar/internal/maintenance"
)

// The old files, with the fields that still mean something.

type oldConfig struct {
	Action                      string   `yaml:"action"`
	ContainerNameFilter         string   `yaml:"containerNameFilter"`
	ContainerLabelFilter        string   `yaml:"containerLabelFilter"`
	ContainerEnvVarFilter       string   `yaml:"containerEnvVarFilter"`
	WorkerCount                 int      `yaml:"workerCount"`
	HTTPClientTimeoutSeconds    int      `yaml:"httpClientTimeoutSeconds"`
	HTTPMaxIdleConns            int      `yaml:"httpMaxIdleConns"`
	HTTPMaxIdleConnsPerHost     int      `yaml:"httpMaxIdleConnsPerHost"`
	HTTPIdleConnTimeoutSeconds  int      `yaml:"httpIdleConnTimeoutSeconds"`
	DockerPingTimeoutSeconds    int      `yaml:"dockerPingTimeoutSeconds"`
	DockerSocketPath            string   `yaml:"dockerSocketPath"`
	ExternalHostname            string   `yaml:"externalHostname"`
	NotificationCooldownSeconds int      `yaml:"notificationCooldownSeconds"`
	StartupDelaySeconds         int      `yaml:"startupDelaySeconds"`
	StartExited                 bool     `yaml:"startExited"`
	RunScriptPath               string   `yaml:"runScriptPath"`
	BootNotification            bool     `yaml:"bootNotification"`
	BootNotificationProfiles    []string `yaml:"bootNotificationProfiles"`
	ActionTimeoutSeconds        int      `yaml:"actionTimeoutSeconds"`
	DisplayTimezone             string   `yaml:"displayTimezone"`
	ServerTimezone              string   `yaml:"serverTimezone"`
	PrimaryBaseURL              string   `yaml:"primaryBaseURL"`
	LogLevel                    string   `yaml:"logLevel"`
	LogToFile                   bool     `yaml:"logToFile"`
	LogRetentionDays            int      `yaml:"logRetentionDays"`
	DashboardLayout             string   `yaml:"dashboardLayout"`
	DashboardRefreshSeconds     int      `yaml:"dashboardRefreshSeconds"`
	Theme                       string   `yaml:"theme"`
}

// fromEnv lists the variables that used to win over config.yaml.
var fromEnv = map[string]string{
	"ACTION": "action", "CONTAINER_NAME": "containerNameFilter", "CONTAINER_LABEL": "containerLabelFilter",
	"CONTAINER_ENV_VAR": "containerEnvVarFilter", "WORKER_COUNT": "workerCount",
	"HTTP_CLIENT_TIMEOUT_SECONDS": "httpClientTimeoutSeconds", "HTTP_MAX_IDLE_CONNS": "httpMaxIdleConns",
	"HTTP_MAX_IDLE_CONNS_PER_HOST": "httpMaxIdleConnsPerHost", "HTTP_IDLE_CONN_TIMEOUT_SECONDS": "httpIdleConnTimeoutSeconds",
	"DOCKER_PING_TIMEOUT_SECONDS": "dockerPingTimeoutSeconds", "DOCKER_SOCKET_PATH": "dockerSocketPath",
	"EXTERNAL_HOSTNAME": "externalHostname", "STARTUP_DELAY_SECONDS": "startupDelaySeconds", "START_EXITED": "startExited",
	"RUN_SCRIPT_PATH": "runScriptPath", "ACTION_TIMEOUT_SECONDS": "actionTimeoutSeconds", "DISPLAY_TIMEZONE": "displayTimezone",
	"SERVER_TIMEZONE":  "serverTimezone",
	"PRIMARY_BASE_URL": "primaryBaseURL", "LOG_LEVEL": "logLevel", "LOG_TO_FILE": "logToFile", "LOG_RETENTION_DAYS": "logRetentionDays",
}

type oldJob struct {
	ID                           string   `yaml:"id"`
	Name                         string   `yaml:"name"`
	Group                        string   `yaml:"group"`
	Enabled                      bool     `yaml:"enabled"`
	Action                       string   `yaml:"action"`
	Script                       string   `yaml:"script"`
	Notifications                []string `yaml:"notifications"`
	ContainerNameFilter          string   `yaml:"containerNameFilter"`
	ContainerLabelFilter         string   `yaml:"containerLabelFilter"`
	ContainerEnvVarFilter        string   `yaml:"containerEnvVarFilter"`
	StartExited                  bool     `yaml:"startExited"`
	RetryCount                   int      `yaml:"retryCount"`
	MaxMonitoringDurationMinutes int      `yaml:"maxMonitoringDurationMinutes"`
	MonitorIntervalSeconds       int      `yaml:"monitorIntervalSeconds"`
	ActionTimeoutSeconds         int      `yaml:"actionTimeoutSeconds"`
	PostActionWaitSeconds        int      `yaml:"postActionWaitSeconds"`
	StableScansRequired          int      `yaml:"stableScansRequired"`
	DockerHostID                 string   `yaml:"dockerHostID"`
	DockerHostIDs                []string `yaml:"dockerHostIDs"`
	HealthCheckScript            string   `yaml:"healthCheckScript"`
}

type oldHost struct {
	ID                     string   `yaml:"id"`
	Name                   string   `yaml:"name"`
	Endpoint               string   `yaml:"endpoint"`
	Enabled                bool     `yaml:"enabled"`
	CA                     string   `yaml:"tls_ca_cert"`
	Cert                   string   `yaml:"tls_cert"`
	Key                    string   `yaml:"tls_key"`
	SkipVerify             bool     `yaml:"tls_skip_verify"`
	Notifications          []string `yaml:"notifications"`
	DownTemplate           string   `yaml:"downTemplate"`
	RecoveryTemplate       string   `yaml:"recoveryTemplate"`
	MonitorIntervalSeconds int      `yaml:"monitorIntervalSeconds"`
	PingTimeoutSeconds     int      `yaml:"pingTimeoutSeconds"`
	OfflineConfirmSeconds  int      `yaml:"offlineConfirmSeconds"`
}

type oldAgent struct {
	ID                 string            `yaml:"id"`
	Name               string            `yaml:"name"`
	Provider           string            `yaml:"provider"`
	Details            map[string]string `yaml:"details"`
	Service            string            `yaml:"service"`
	Enabled            bool              `yaml:"enabled"`
	IsDefault          bool              `yaml:"is_default"`
	Templates          oldWords          `yaml:"templates"`
	BurstLimit         int               `yaml:"burstLimit"`
	BurstWindowMinutes int               `yaml:"burstWindowMinutes"`
	DailyLimit         int               `yaml:"dailyLimit"`
	OnLimitAction      string            `yaml:"onLimitAction"`
	AutoSuspendOnError bool              `yaml:"autoSuspendOnError"`
	SuspendedUntil     *time.Time        `yaml:"suspendedUntil"`
}

type oldWords struct {
	Titles map[string]string `yaml:"titles"`
	Texts  map[string]string `yaml:",inline"`
}

type oldSignIn struct {
	Enabled  bool   `yaml:"enabled"`
	Username string `yaml:"username"`
	Hash     string `yaml:"password_hash"`
}

type oldFiles struct {
	config  oldConfig
	jobs    []oldJob
	hosts   []oldHost
	agents  []oldAgent
	words   map[string]oldWords
	windows []maintenance.Window
	scripts []struct {
		ID, Name, Path string
		Enabled        bool
	}
	signIn *oldSignIn
}

// Found says whether the folder holds a setup from before version 1.0.
func Found(dir string, getenv func(string) string) bool {
	for _, name := range []string{"CONTAINER_NAME", "CONTAINER_LABEL", "CONTAINER_ENV_VAR"} {
		if getenv(name) != "" {
			return true // a first check described where the container was made
		}
	}
	for _, name := range []string{"config.yaml", "jobs.yaml", "rules.yaml", "auth.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func read(dir string, getenv func(string) string) (f oldFiles, err error) {
	raw := map[string]any{}
	var jobs struct {
		Jobs, Rules []oldJob
	}
	var hosts struct{ Profiles []oldHost }
	var agents struct{ Profiles []oldAgent }
	var words struct{ Templates map[string]oldWords }
	var windows struct{ Windows []maintenance.Window }
	scripts := struct {
		Scripts *[]struct {
			ID, Name, Path string
			Enabled        bool
		}
	}{&f.scripts}
	jobFile := "jobs.yaml"
	if _, err := os.Stat(filepath.Join(dir, jobFile)); errors.Is(err, fs.ErrNotExist) {
		jobFile = "rules.yaml" // its name in the first versions
	}
	for name, into := range map[string]any{
		"config.yaml": &raw, jobFile: &jobs, "docker_hosts.yaml": &hosts, "notifications.yaml": &agents,
		"notification_templates.yaml": &words, "maintenance.yaml": &windows, "scripts.yaml": &scripts, "auth.yaml": &f.signIn,
	} {
		if err := load(filepath.Join(dir, name), into); err != nil {
			return f, err
		}
	}
	for env, key := range fromEnv {
		if v := getenv(env); v != "" {
			var n yaml.Node
			n.SetString(v)
			n.Tag = "" // let a number be a number
			raw[key] = &n
		}
	}
	f.config = oldConfig{Action: "restart", WorkerCount: 2, NotificationCooldownSeconds: 3600, LogLevel: "info", LogToFile: true}
	merged, err := yaml.Marshal(raw)
	if err != nil {
		return f, err
	}
	if err := yaml.Unmarshal(merged, &f.config); err != nil {
		return f, fmt.Errorf("config.yaml: %w", err)
	}
	f.jobs, f.hosts, f.agents, f.words, f.windows = append(
		jobs.Jobs,
		jobs.Rules...), hosts.Profiles, agents.Profiles, words.Templates, windows.Windows
	return f, nil
}

func load(path string, into any) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- fixed names in the config folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}
