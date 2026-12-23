// Package send delivers one message through one service. Every service is a type with
// the same two methods, so adding one means adding a file and a line in New.
package send

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"chowkidar/internal/secret"
)

// Tone decides a message's colour and how loud it is.
type Tone int

const (
	Info Tone = iota
	Good
	Bad
)

// Message is what a person reads.
type Message struct {
	Title string
	Text  string
	Link  string // where "Open it" goes, or empty
	Tone  Tone

	// For an app that needs a person: where "Restart it" goes, and what a button that
	// answers by itself says back. Either may be empty.
	Restart string
	Press   string
}

// The words on the buttons.
const (
	openIt    = "Open it"
	restartIt = "Restart it"
)

type link struct{ name, to string }

// links are the places a message leads to, the most useful first.
func (m Message) links() (out []link) {
	if m.Restart != "" {
		out = append(out, link{restartIt, m.Restart})
	}
	if m.Link != "" {
		out = append(out, link{openIt, m.Link})
	}
	return out
}

// Service delivers messages to one place.
type Service interface {
	// Post sends a new message and returns what Edit needs to find it again.
	Post(ctx context.Context, m Message) (ref string, err error)
	// Edit replaces a message that was sent before. ErrNoEdit means the service can't.
	Edit(ctx context.Context, ref string, m Message) error
}

// ErrNoEdit means this message can't be changed any more.
var ErrNoEdit = errors.New("a sent message can't be changed here")

// BusyError means the service has had enough for now.
type BusyError struct{ After time.Duration }

func (e BusyError) Error() string { return "the service asked to wait " + e.After.String() }

// noEdit is for services whose messages are final.
type noEdit struct{}

func (noEdit) Edit(context.Context, string, Message) error { return ErrNoEdit }

// details are an agent's fields, read by name.
type details map[string]secret.Text

func (d details) get(name string) string { return strings.TrimSpace(d[name].Reveal()) }

func (d details) yes(name string) bool {
	switch strings.ToLower(d.get(name)) {
	case "true", "yes", "1", "on":
		return true
	}
	return false
}

// need returns an error naming the first field that is empty.
func (d details) need(names ...string) error {
	for _, n := range names {
		if d.get(n) == "" {
			return fmt.Errorf("%s is missing", n)
		}
	}
	return nil
}

// New returns the service an agent uses.
func New(service string, fields map[string]secret.Text, web *http.Client) (Service, error) {
	d := details(fields)
	switch service {
	case "telegram":
		return telegram{d, web, "https://api.telegram.org"}, d.need("bottoken", "chatid")
	case "discord":
		return discord{d, web}, d.need("webhookurl")
	case "slack":
		return slack{noEdit{}, d, web}, d.need("webhookurl")
	case "ntfy":
		return ntfy{noEdit{}, d, web}, d.need("host", "topic")
	case "gotify":
		return gotify{noEdit{}, d, web}, d.need("host", "token")
	case "pover":
		return pushover{noEdit{}, d, web, "https://api.pushover.net"}, d.need("user", "token")
	case "webhook":
		return webhook{noEdit{}, d, web}, d.need("url")
	case "mailto":
		return email{noEdit{}, d}, d.need("host", "to")
	}
	return nil, fmt.Errorf("%q isn't a service I can send to", service)
}

// webURL adds https:// to an address typed without it.
func webURL(host string) string {
	host = strings.TrimRight(host, "/")
	if !strings.Contains(host, "://") {
		return "https://" + host
	}
	return host
}

// call sends JSON and reads the JSON answer into out, when given.
func call(ctx context.Context, web *http.Client, method, url string, body any, headers map[string]string, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(raw))
	if err != nil {
		return errors.New("the address can't be used") // the cause would show the token in it
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := web.Do(req)
	if err != nil {
		return hide(err)
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return hide(err)
	}
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return BusyError{wait(res.Header.Get("Retry-After"))}
	case res.StatusCode >= 300:
		return StatusError{res.StatusCode, strings.TrimSpace(string(answer[:min(len(answer), 200)]))}
	case out == nil || len(answer) == 0:
		return nil
	}
	return json.Unmarshal(answer, out)
}

// StatusError is an answer that says no.
type StatusError struct {
	Code int
	Said string
}

func (e StatusError) Error() string { return fmt.Sprintf("it answered %d: %s", e.Code, e.Said) }

// hide drops the address from a web error, because tokens are often part of it.
func hide(err error) error {
	var u interface{ Unwrap() error }
	if errors.As(err, &u) && strings.Contains(err.Error(), "://") {
		return u.Unwrap()
	}
	return err
}

func wait(header string) time.Duration {
	if n, err := strconv.ParseFloat(header, 64); err == nil && n > 0 {
		return time.Duration(n * float64(time.Second))
	}
	return time.Minute
}
