// Package maintenance knows when a maintenance window is open: once, by hand, on a
// cron schedule, or on certain days.
package maintenance

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adhocore/gronx"
)

// Window describes a period during which monitoring is paused for
// selected jobs and/or Docker hosts.
type Window struct {
	ID          string `yaml:"id" json:"id"`
	Title       string `yaml:"title" json:"title"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`

	// Active is the master on/off switch. For the "manual" strategy it IS the
	// toggle; for scheduled strategies it lets a window be paused without
	// being deleted (the schedule only matters while Active is true).
	Active bool `yaml:"active" json:"active"`

	// What this window pauses. A job ID pauses just that job; a Docker host ID
	// pauses every job pinned to that host plus the host's own connectivity
	// monitoring. The built-in "local" host additionally pauses the entire
	// scan cycle.
	JobIDs        []string `yaml:"jobIDs,omitempty" json:"jobIDs,omitempty"`
	Everything    bool     `yaml:"everything,omitempty" json:"everything,omitempty"`
	DockerHostIDs []string `yaml:"dockerHostIDs,omitempty" json:"dockerHostIDs,omitempty"`

	Strategy string `yaml:"strategy" json:"strategy"`

	// OnStart controls how jobs/actions already queued or in flight against
	// this window's targets are handled the moment the window opens — see
	// the OnStart* constants. Defaults to "allow-finish".
	OnStart string `yaml:"onStart,omitempty" json:"onStart,omitempty"`

	Single        *Single    `yaml:"single,omitempty" json:"single,omitempty"`
	Cron          *Cron      `yaml:"cron,omitempty" json:"cron,omitempty"`
	RecurInterval *EveryDays `yaml:"recurInterval,omitempty" json:"recurInterval,omitempty"`
	RecurWeekly   *Weekly    `yaml:"recurWeekly,omitempty" json:"recurWeekly,omitempty"`
	RecurMonthly  *Monthly   `yaml:"recurMonthly,omitempty" json:"recurMonthly,omitempty"`

	// Shared by the cron + recurring strategies; left empty for manual & single.
	Timezone      string     `yaml:"timezone,omitempty" json:"timezone,omitempty"`
	EffectiveFrom *time.Time `yaml:"effectiveFrom,omitempty" json:"effectiveFrom,omitempty"`
	EffectiveTo   *time.Time `yaml:"effectiveTo,omitempty" json:"effectiveTo,omitempty"`

	CreatedAt time.Time `yaml:"createdAt" json:"createdAt"`
	UpdatedAt time.Time `yaml:"updatedAt" json:"updatedAt"`
}

// Strategy identifiers.
const (
	WhenManual   = "manual"
	WhenSingle   = "single"
	WhenCron     = "cron"
	WhenInterval = "recur-interval"
	WhenWeekly   = "recur-day-of-week"
	WhenMonthly  = "recur-day-of-month"
)

// OnStart identifiers — how in-flight/queued jobs targeting this window's
// jobs/hosts are handled the moment it opens. See Window.OnStart.
const (
	// LetFinish cancels actions queued for this window's
	// targets that haven't started a Docker call yet, but lets anything
	// already in flight run to completion.
	LetFinish = "allow-finish"
	// CancelRunning cancels everything for the window's
	// targets, including Docker calls already in flight, by cancelling the
	// action's context. This can leave a container mid-restart/-stop in an
	// inconsistent state that may need a manual check.
	CancelRunning = "force-cancel"
)

// Single is a one-off start/end timestamp range.
type Single struct {
	Start time.Time `yaml:"start" json:"start"`
	End   time.Time `yaml:"end" json:"end"`
}

// Cron fires on a cron schedule, each occurrence lasting DurationMinutes.
type Cron struct {
	Expression      string `yaml:"expression" json:"expression"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

// EveryDays fires every EveryDays days at TimeOfDay ("HH:MM").
type EveryDays struct {
	EveryDays       int    `yaml:"everyDays" json:"everyDays"`
	TimeOfDay       string `yaml:"timeOfDay" json:"timeOfDay"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

// Weekly fires on the given weekdays (0=Sunday..6=Saturday) at TimeOfDay.
type Weekly struct {
	Weekdays        []int  `yaml:"weekdays" json:"weekdays"`
	TimeOfDay       string `yaml:"timeOfDay" json:"timeOfDay"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

// Monthly fires on the given days-of-month (1..31) at TimeOfDay.
type Monthly struct {
	DaysOfMonth     []int  `yaml:"daysOfMonth" json:"daysOfMonth"`
	TimeOfDay       string `yaml:"timeOfDay" json:"timeOfDay"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

func Normalize(in Window) (Window, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	in.Strategy = strings.ToLower(strings.TrimSpace(in.Strategy))
	in.Timezone = strings.TrimSpace(in.Timezone)
	in.OnStart = strings.ToLower(strings.TrimSpace(in.OnStart))
	if in.OnStart == "" || in.OnStart == "cancel-queued" {
		in.OnStart = LetFinish
	}

	in.JobIDs = dedupeNonEmpty(in.JobIDs)
	in.DockerHostIDs = dedupeNonEmpty(in.DockerHostIDs)

	if in.Title == "" {
		return Window{}, fmt.Errorf("maintenance window title is required")
	}
	if !isSupportedWhen(in.Strategy) {
		return Window{}, fmt.Errorf("unsupported maintenance strategy %q", in.Strategy)
	}
	if !isSupportedOnStart(in.OnStart) {
		return Window{}, fmt.Errorf("unsupported onStart behaviour %q", in.OnStart)
	}
	if !in.Everything && len(in.JobIDs) == 0 && len(in.DockerHostIDs) == 0 {
		return Window{}, fmt.Errorf("at least one affected job or Docker host is required")
	}
	if len(in.JobIDs) > 0 && len(in.DockerHostIDs) > 0 {
		return Window{}, fmt.Errorf("a maintenance window can target either jobs or Docker hosts, not both")
	}

	// Defensive: clear all strategy sub-configs, then re-populate (and validate)
	// only the one that matches — prevents stale data from a prior strategy
	// switch lingering in storage.
	single, cron, interval, weekly, monthly := in.Single, in.Cron, in.RecurInterval, in.RecurWeekly, in.RecurMonthly
	in.Single, in.Cron, in.RecurInterval, in.RecurWeekly, in.RecurMonthly = nil, nil, nil, nil, nil

	switch in.Strategy {
	case WhenManual:
		if err := requireValidTimezone(in.Timezone); err != nil {
			return Window{}, err
		}

	case WhenSingle:
		if single == nil {
			return Window{}, fmt.Errorf("single window requires a start and end time")
		}
		if !single.End.After(single.Start) {
			return Window{}, fmt.Errorf("single window end must be after start")
		}
		in.Single = single
		in.Timezone = ""
		in.EffectiveFrom = nil
		in.EffectiveTo = nil

	case WhenCron:
		if cron == nil {
			return Window{}, fmt.Errorf("cron strategy requires an expression and duration")
		}
		cron.Expression = strings.TrimSpace(cron.Expression)
		if !gronx.IsValid(cron.Expression) {
			return Window{}, fmt.Errorf("invalid cron expression %q", cron.Expression)
		}
		if cron.DurationMinutes <= 0 {
			return Window{}, fmt.Errorf("cron strategy requires a positive duration in minutes")
		}
		if err := requireValidTimezone(in.Timezone); err != nil {
			return Window{}, err
		}
		in.Cron = cron

	case WhenInterval:
		if interval == nil {
			return Window{}, fmt.Errorf("recurring-interval strategy requires its fields")
		}
		if interval.EveryDays < 1 {
			return Window{}, fmt.Errorf("recurring-interval requires \"every N days\" to be at least 1")
		}
		if _, _, err := parseTimeOfDay(interval.TimeOfDay); err != nil {
			return Window{}, err
		}
		if interval.DurationMinutes <= 0 {
			return Window{}, fmt.Errorf("recurring-interval requires a positive duration in minutes")
		}
		if err := requireValidTimezone(in.Timezone); err != nil {
			return Window{}, err
		}
		in.RecurInterval = interval

	case WhenWeekly:
		if weekly == nil || len(weekly.Weekdays) == 0 {
			return Window{}, fmt.Errorf("recurring-day-of-week requires at least one weekday")
		}
		days, err := dedupeIntsInRange(weekly.Weekdays, 0, 6, "weekday")
		if err != nil {
			return Window{}, err
		}
		weekly.Weekdays = days
		if _, _, err := parseTimeOfDay(weekly.TimeOfDay); err != nil {
			return Window{}, err
		}
		if weekly.DurationMinutes <= 0 {
			return Window{}, fmt.Errorf("recurring-day-of-week requires a positive duration in minutes")
		}
		if err := requireValidTimezone(in.Timezone); err != nil {
			return Window{}, err
		}
		in.RecurWeekly = weekly

	case WhenMonthly:
		if monthly == nil || len(monthly.DaysOfMonth) == 0 {
			return Window{}, fmt.Errorf("recurring-day-of-month requires at least one day of month")
		}
		days, err := dedupeIntsInRange(monthly.DaysOfMonth, 1, 31, "day of month")
		if err != nil {
			return Window{}, err
		}
		monthly.DaysOfMonth = days
		if _, _, err := parseTimeOfDay(monthly.TimeOfDay); err != nil {
			return Window{}, err
		}
		if monthly.DurationMinutes <= 0 {
			return Window{}, fmt.Errorf("recurring-day-of-month requires a positive duration in minutes")
		}
		if err := requireValidTimezone(in.Timezone); err != nil {
			return Window{}, err
		}
		in.RecurMonthly = monthly
	}

	if in.EffectiveFrom != nil && in.EffectiveTo != nil && !in.EffectiveTo.After(*in.EffectiveFrom) {
		return Window{}, fmt.Errorf("effective date range end must be after start")
	}

	return in, nil
}

func isSupportedOnStart(v string) bool {
	switch v {
	case LetFinish, CancelRunning:
		return true
	default:
		return false
	}
}

func isSupportedWhen(strategy string) bool {
	switch strategy {
	case WhenManual, WhenSingle, WhenCron,
		WhenInterval, WhenWeekly, WhenMonthly:
		return true
	default:
		return false
	}
}

func requireValidTimezone(tz string) error {
	if tz == "" {
		return fmt.Errorf("a timezone is required for this strategy")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	return nil
}

// parseTimeOfDay parses an "HH:MM" 24-hour time string.
func parseTimeOfDay(s string) (hour, minute int, err error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid time of day %q — expected \"HH:MM\"", s)
	}
	hour, err = strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, 0, fmt.Errorf("invalid time of day %q — hour must be 0-23", s)
	}
	minute, err = strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, 0, fmt.Errorf("invalid time of day %q — minute must be 0-59", s)
	}
	return hour, minute, nil
}

func dedupeNonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, id := range in {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func dedupeIntsInRange(in []int, min, max int, label string) ([]int, error) {
	out := make([]int, 0, len(in))
	seen := make(map[int]bool, len(in))
	for _, n := range in {
		if n < min || n > max {
			return nil, fmt.Errorf("%s %d is out of range %d-%d", label, n, min, max)
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out, nil
}
