// Package maintenance knows when a maintenance window is open: once, by hand, on a
// cron schedule, or on certain days.
package maintenance

import (
	"errors"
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
	ID          string `yaml:"id"                    json:"id"`
	Title       string `yaml:"title"                 json:"title"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`

	// Active is the master on/off switch. For the "manual" strategy it IS the
	// toggle; for scheduled strategies it lets a window be paused without
	// being deleted (the schedule only matters while Active is true).
	Active bool `yaml:"active" json:"active"`

	// What this window pauses. A job ID pauses just that job; a Docker host ID
	// pauses every job pinned to that host plus the host's own connectivity
	// monitoring. The built-in "local" host additionally pauses the entire
	// scan cycle.
	JobIDs        []string `yaml:"jobIDs,omitempty"        json:"jobIDs,omitempty"`
	Everything    bool     `yaml:"everything,omitempty"    json:"everything,omitempty"`
	DockerHostIDs []string `yaml:"dockerHostIDs,omitempty" json:"dockerHostIDs,omitempty"`

	Strategy string `yaml:"strategy" json:"strategy"`

	// OnStart controls how jobs/actions already queued or in flight against
	// this window's targets are handled the moment the window opens — see
	// the OnStart* constants. Defaults to "allow-finish".
	OnStart string `yaml:"onStart,omitempty" json:"onStart,omitempty"`

	Single        *Single    `yaml:"single,omitempty"        json:"single,omitempty"`
	Cron          *Cron      `yaml:"cron,omitempty"          json:"cron,omitempty"`
	RecurInterval *EveryDays `yaml:"recurInterval,omitempty" json:"recurInterval,omitempty"`
	RecurWeekly   *Weekly    `yaml:"recurWeekly,omitempty"   json:"recurWeekly,omitempty"`
	RecurMonthly  *Monthly   `yaml:"recurMonthly,omitempty"  json:"recurMonthly,omitempty"`

	// Shared by the cron + recurring strategies; left empty for manual & single.
	Timezone      string     `yaml:"timezone,omitempty"      json:"timezone,omitempty"`
	EffectiveFrom *time.Time `yaml:"effectiveFrom,omitempty" json:"effectiveFrom,omitempty"`
	EffectiveTo   *time.Time `yaml:"effectiveTo,omitempty"   json:"effectiveTo,omitempty"`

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
	End   time.Time `yaml:"end"   json:"end"`
}

// Cron fires on a cron schedule, each occurrence lasting DurationMinutes.
type Cron struct {
	Expression      string `yaml:"expression"      json:"expression"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

// EveryDays fires every EveryDays days at TimeOfDay ("HH:MM").
type EveryDays struct {
	EveryDays       int    `yaml:"everyDays"       json:"everyDays"`
	TimeOfDay       string `yaml:"timeOfDay"       json:"timeOfDay"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

// Weekly fires on the given weekdays (0=Sunday..6=Saturday) at TimeOfDay.
type Weekly struct {
	Weekdays        []int  `yaml:"weekdays"        json:"weekdays"`
	TimeOfDay       string `yaml:"timeOfDay"       json:"timeOfDay"`
	DurationMinutes int    `yaml:"durationMinutes" json:"durationMinutes"`
}

// Monthly fires on the given days-of-month (1..31) at TimeOfDay.
type Monthly struct {
	DaysOfMonth     []int  `yaml:"daysOfMonth"     json:"daysOfMonth"`
	TimeOfDay       string `yaml:"timeOfDay"       json:"timeOfDay"`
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

	if err := in.keepOnlyItsTimes(); err != nil {
		return Window{}, err
	}
	if in.EffectiveFrom != nil && in.EffectiveTo != nil && !in.EffectiveTo.After(*in.EffectiveFrom) {
		return Window{}, fmt.Errorf("effective date range end must be after start")
	}

	return in, nil
}

// keepOnlyItsTimes checks the part that belongs to the strategy, and drops the parts of
// the others, which are left behind when someone switches between them.
func (w *Window) keepOnlyItsTimes() error {
	was := *w
	w.Single, w.Cron, w.RecurInterval, w.RecurWeekly, w.RecurMonthly = nil, nil, nil, nil, nil
	var err error
	switch w.Strategy {
	case WhenManual:
	case WhenSingle:
		w.Single, err = was.Single.checked()
		w.Timezone, w.EffectiveFrom, w.EffectiveTo = "", nil, nil
		return err // its times are moments, the same in every zone
	case WhenCron:
		w.Cron, err = was.Cron.checked()
	case WhenInterval:
		w.RecurInterval, err = was.RecurInterval.checked()
	case WhenWeekly:
		w.RecurWeekly, err = was.RecurWeekly.checked()
	case WhenMonthly:
		w.RecurMonthly, err = was.RecurMonthly.checked()
	}
	if err != nil {
		return err
	}
	return requireValidTimezone(w.Timezone)
}

func (s *Single) checked() (*Single, error) {
	if s == nil {
		return nil, errors.New("single window requires a start and end time")
	}
	if !s.End.After(s.Start) {
		return nil, errors.New("single window end must be after start")
	}
	return s, nil
}

func (c *Cron) checked() (*Cron, error) {
	if c == nil {
		return nil, errors.New("cron strategy requires an expression and duration")
	}
	c.Expression = strings.TrimSpace(c.Expression)
	if !gronx.IsValid(c.Expression) {
		return nil, fmt.Errorf("invalid cron expression %q", c.Expression)
	}
	if c.DurationMinutes <= 0 {
		return nil, errors.New("cron strategy requires a positive duration in minutes")
	}
	return c, nil
}

func (r *EveryDays) checked() (*EveryDays, error) {
	if r == nil {
		return nil, errors.New("recurring-interval strategy requires its fields")
	}
	if r.EveryDays < 1 {
		return nil, errors.New("recurring-interval requires \"every N days\" to be at least 1")
	}
	return r, span("recurring-interval", r.TimeOfDay, r.DurationMinutes)
}

func (r *Weekly) checked() (*Weekly, error) {
	if r == nil || len(r.Weekdays) == 0 {
		return nil, errors.New("recurring-day-of-week requires at least one weekday")
	}
	days, err := dedupeIntsInRange(r.Weekdays, 0, 6, "weekday")
	if err != nil {
		return nil, err
	}
	r.Weekdays = days
	return r, span("recurring-day-of-week", r.TimeOfDay, r.DurationMinutes)
}

func (r *Monthly) checked() (*Monthly, error) {
	if r == nil || len(r.DaysOfMonth) == 0 {
		return nil, errors.New("recurring-day-of-month requires at least one day of month")
	}
	days, err := dedupeIntsInRange(r.DaysOfMonth, 1, 31, "day of month")
	if err != nil {
		return nil, err
	}
	r.DaysOfMonth = days
	return r, span("recurring-day-of-month", r.TimeOfDay, r.DurationMinutes)
}

// span checks when something starts on its days, and how long it lasts.
func span(strategy, timeOfDay string, minutes int) error {
	if _, _, err := parseTimeOfDay(timeOfDay); err != nil {
		return err
	}
	if minutes <= 0 {
		return fmt.Errorf("%s requires a positive duration in minutes", strategy)
	}
	return nil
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
