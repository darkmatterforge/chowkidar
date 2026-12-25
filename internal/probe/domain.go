package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// registryList says which registry knows a name, for each ending such as com.
const registryList = "https://data.iana.org/rdap/dns.json"

// Registries limit how often anyone may ask, and a name runs out once a year, so an
// answer is kept much longer than the time between two checks.
const (
	keepName  = 12 * time.Hour
	keepError = 15 * time.Minute
	keepList  = 7 * 24 * time.Hour
)

// registries asks who runs a name, and until when it is registered.
type registries struct {
	list string

	mu       sync.Mutex
	servers  map[string]string // by ending
	servedAt time.Time
	names    map[string]registered
}

type registered struct {
	until time.Time
	by    string
	err   error
	stale time.Time
}

var names = &registries{list: registryList, names: map[string]registered{}}

// domain sees how long a name is still registered. Rule: registered.
func domain(ctx context.Context, t Target, web *http.Client, s *seen) error {
	return names.check(ctx, t.Address, web, s)
}

func (r *registries) check(ctx context.Context, address string, web *http.Client, s *seen) error {
	host := address
	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}
	host, _, _ = strings.Cut(host, "/")
	host, _ = split(host, "")
	name, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(strings.TrimSuffix(host, ".")))
	if err != nil {
		return fmt.Errorf("%q isn't a domain name", address)
	}
	got := r.ask(ctx, name, web)
	if got.err != nil {
		return got.err
	}
	left := time.Until(got.until)
	s.fact("Domain", "%s", name)
	s.fact("Registered until", "%s", got.until.Format("2 January 2006"))
	if got.by != "" {
		s.fact("Registered with", "%s", got.by)
	}
	if v, on := s.want("registered"); on {
		switch least, err := Length(v); {
		case err != nil:
			s.fail("the limit for the domain, %q, isn't a time", v)
		case left < 0:
			s.fail("%s has run out", name)
		case left < least:
			s.fail("%s runs out in %s", name, short(left))
		}
	}
	return nil
}

// ask gives the answer that is kept, or asks the registry.
func (r *registries) ask(ctx context.Context, name string, web *http.Client) registered {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.names[name]; ok && time.Now().Before(old.stale) {
		return old
	}
	got := r.fetch(ctx, name, web)
	if ctx.Err() != nil {
		return got // that says nothing about the name
	}
	got.stale = time.Now().Add(keepName)
	if got.err != nil {
		got.stale = time.Now().Add(keepError)
	}
	r.names[name] = got
	return got
}

func (r *registries) fetch(ctx context.Context, name string, web *http.Client) (got registered) {
	server, err := r.server(ctx, name, web)
	if err != nil {
		return registered{err: err}
	}
	var out struct {
		Events []struct {
			Action string    `json:"eventAction"`
			Date   time.Time `json:"eventDate"`
		}
		Entities []struct {
			Roles []string
			Card  []any `json:"vcardArray"`
		}
	}
	switch code, err := getJSON(ctx, web, strings.TrimRight(server, "/")+"/domain/"+name, &out); {
	case code == http.StatusNotFound:
		return registered{err: fmt.Errorf("nobody has registered %s", name)}
	case err != nil:
		return registered{err: fmt.Errorf("the registry of %s: %w", name, err)}
	}
	for _, e := range out.Events {
		if e.Action == "expiration" {
			got.until = e.Date
		}
	}
	if got.until.IsZero() {
		return registered{err: fmt.Errorf("the registry doesn't say when %s runs out", name)}
	}
	for _, e := range out.Entities {
		if strings.Contains(strings.Join(e.Roles, " "), "registrar") {
			got.by = cardName(e.Card)
		}
	}
	return got
}

// server finds the registry for a name's ending.
func (r *registries) server(ctx context.Context, name string, web *http.Client) (string, error) {
	if time.Since(r.servedAt) > keepList {
		var out struct{ Services [][][]string }
		if _, err := getJSON(ctx, web, r.list, &out); err != nil {
			return "", fmt.Errorf("the list of registries: %w", err)
		}
		r.servers, r.servedAt = map[string]string{}, time.Now()
		for _, s := range out.Services {
			if len(s) == 2 && len(s[1]) > 0 {
				for _, ending := range s[0] {
					r.servers[ending] = s[1][0]
				}
			}
		}
	}
	ending := name[strings.LastIndex(name, ".")+1:]
	if at := r.servers[ending]; at != "" {
		return at, nil
	}
	return "", fmt.Errorf("the registry of .%s doesn't say when its names run out", ending)
}

// cardName reads the full name out of a contact card, which is a list of lists.
func cardName(card []any) string {
	if len(card) < 2 {
		return ""
	}
	lines, _ := card[1].([]any)
	for _, l := range lines {
		if f, _ := l.([]any); len(f) > 3 && f[0] == "fn" {
			name, _ := f[3].(string)
			return name
		}
	}
	return ""
}

func getJSON(ctx context.Context, web *http.Client, address string, out any) (code int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/rdap+json, application/json")
	res, err := web.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("it answered with status %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out) != nil {
		return res.StatusCode, errors.New("its answer can't be read")
	}
	return res.StatusCode, nil
}
