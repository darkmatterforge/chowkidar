// Package probe looks at things outside Docker: websites, databases, ports, names and
// scripts. Each kind is a function that asks once and says what it saw; which of those
// answers count as healthy is up to the check's own rules.
package probe

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Target is what a check looks at.
type Target struct {
	Kind       string
	Address    string // a web address, host, host:port, or name
	Port       string
	Method     string
	User       string
	Password   string
	Token      string
	TLS        string // require, prefer, off
	SkipVerify bool
	Database   string
	Query      string
	Record     string // for DNS
	Server     string // the DNS server to ask
	Script     string
	Expect     map[string]string // the rules that are on, by name
	Last       time.Time         // the last signal of a heartbeat
	LastOK     bool
	Zone       *time.Location
}

// Fact is one thing that was seen, for people to read.
type Fact struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Answer is what came back.
type Answer struct {
	Healthy bool
	Why     string // the first rule that failed, or a short word when healthy
	Facts   []Fact
	Took    time.Duration
}

// seen collects facts and the first rule that failed.
type seen struct {
	expect map[string]string
	facts  []Fact
	failed string
}

func (s *seen) fact(name string, format string, args ...any) {
	s.facts = append(s.facts, Fact{name, fmt.Sprintf(format, args...)})
}

func (s *seen) fail(format string, args ...any) {
	if s.failed == "" {
		s.failed = fmt.Sprintf(format, args...)
	}
}

// want returns the value of a rule, and whether the rule is on.
func (s *seen) want(rule string) (string, bool) {
	v, ok := s.expect[rule]
	return strings.TrimSpace(v), ok
}

// under fails when a measured number isn't below the rule's limit, such as 80%.
func (s *seen) under(rule, what string, got float64, unit string) {
	v, ok := s.want(rule)
	if !ok {
		return
	}
	limit, err := strconv.ParseFloat(strings.TrimRight(v, "% "), 64)
	if err != nil {
		s.fail("the limit for %s, %q, isn't a number", what, v)
	} else if got >= limit {
		s.fail("%s is %s%s, above %s%s", what, number(got), unit, number(limit), unit)
	}
}

// within fails when something took longer than the rule allows, such as 200 ms.
func (s *seen) within(rule, what string, got time.Duration) {
	v, ok := s.want(rule)
	if !ok {
		return
	}
	limit, err := Length(v)
	if err != nil {
		s.fail("the limit for %s, %q, isn't a time", what, v)
	} else if got > limit {
		s.fail("%s took %s, above %s", what, short(got), short(limit))
	}
}

var kinds = map[string]func(context.Context, Target, *http.Client, *seen) error{
	"http": website, "certificate": certificate, "postgres": postgres, "mysql": mysqlDB, "redis": redis, "mongo": mongoDB,
	"domain": domain, "tcp": port, "ping": ping, "dns": dns, "script": ownScript, "heartbeat": heartbeat,
}

// Kinds lists what can be looked at.
func Kinds() []string {
	out := make([]string, 0, len(kinds))
	for k := range kinds {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Ask looks once. A thing that can't be reached is an unhealthy answer, not an error.
func Ask(ctx context.Context, t Target, web *http.Client) Answer {
	do := kinds[t.Kind]
	if do == nil {
		return Answer{Why: fmt.Sprintf("there is no kind of check called %q", t.Kind)}
	}
	s := &seen{expect: t.Expect}
	began := time.Now()
	err := do(ctx, t, web, s)
	took := time.Since(began)
	switch {
	case ctx.Err() != nil:
		s.failed = "no response within " + short(took)
	case err != nil:
		s.failed = plain(err)
	default:
		s.within("faster", "the response", took)
	}
	s.fact("Response time", "%s", short(took))
	if s.failed != "" {
		return Answer{Why: s.failed, Facts: s.facts, Took: took}
	}
	return Answer{Healthy: true, Why: "healthy", Facts: s.facts, Took: took}
}

// plain keeps the last, most telling part of a long chain of errors.
func plain(err error) string {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			break
		}
		err = inner
	}
	why := strings.TrimSuffix(err.Error(), ".")
	low := strings.ToLower(why)
	for _, sign := range []string{"authentication failed", "access denied", "wrongpass", "noauth"} {
		if strings.Contains(low, sign) {
			return "authentication failed"
		}
	}
	return why
}

// Length reads a time the way people type it: 200 ms, 1.5s, 5 minutes, 14 days.
func Length(v string) (time.Duration, error) {
	v = strings.ToLower(strings.ReplaceAll(v, " ", ""))
	i := strings.IndexFunc(v, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if i <= 0 {
		return 0, fmt.Errorf("%q isn't a time", v)
	}
	n, err := strconv.ParseFloat(v[:i], 64)
	if err != nil {
		return 0, err
	}
	unit := map[string]time.Duration{
		"ms": time.Millisecond, "s": time.Second, "sec": time.Second, "second": time.Second, "m": time.Minute, "min": time.Minute, "minute": time.Minute,
		"h": time.Hour, "hour": time.Hour, "d": 24 * time.Hour, "day": 24 * time.Hour,
	}
	u, ok := unit[v[i:]]
	if !ok {
		u, ok = unit[strings.TrimSuffix(v[i:], "s")]
	}
	if !ok {
		return 0, fmt.Errorf("%q isn't a time", v)
	}
	return time.Duration(n * float64(u)), nil
}

func short(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	case d < time.Minute:
		return number(d.Seconds()) + " seconds"
	case d < 48*time.Hour:
		return d.Round(time.Minute).String()
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

func number(f float64) string { return strconv.FormatFloat(float64(int(f*10+0.5))/10, 'f', -1, 64) }
