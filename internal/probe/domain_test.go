package probe

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestADomainWarnsBeforeItRunsOut(t *testing.T) {
	asked := 0
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/list", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"services":[[["com","net"],["%s/com/"]]]}`, srv.URL)
	})
	mux.HandleFunc("/com/domain/{name}", func(w http.ResponseWriter, r *http.Request) {
		asked++
		days := map[string]int{"fine.com": 200, "soon.com": 10, "gone.com": -3}
		d, ok := days[r.PathValue("name")]
		switch {
		case r.PathValue("name") == "silent.com":
			_, _ = fmt.Fprint(w, `{"events":[]}`)
		case !ok:
			http.NotFound(w, r)
		default:
			_, _ = fmt.Fprintf(
				w,
				`{"events":[{"eventAction":"registration","eventDate":"2001-01-01T00:00:00Z"},{"eventAction":"expiration","eventDate":%q}],
				"entities":[{"roles":["registrar"],"vcardArray":["vcard",[["version",{},"text","4.0"],["fn",{},"text","Names Ltd"]]]}]}`,
				time.Now().AddDate(0, 0, d).Add(time.Hour).UTC().Format(time.RFC3339),
			)
		}
	})
	r := &registries{list: srv.URL + "/list", names: map[string]registered{}}
	for address, want := range map[string]string{
		"https://www.fine.com/shop": "", "soon.com": "soon.com runs out in 10 days", "gone.com": "gone.com has run out",
		"nobody.com": "nobody has registered nobody.com", "silent.com": "the registry doesn't say when silent.com runs out",
		"shop.co.nz": "the registry of .nz doesn't say when its names run out", "com": `"com" isn't a domain name`,
	} {
		s := &seen{expect: map[string]string{"registered": "30 days"}}
		got := ""
		if err := r.check(t.Context(), address, srv.Client(), s); err != nil {
			got = err.Error()
		} else {
			got = s.failed
		}
		if got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
		if address == "soon.com" && !strings.Contains(fmt.Sprint(s.facts), "Names Ltd") {
			t.Error(s.facts)
		}
	}
	before := asked
	_ = r.check(t.Context(), "fine.com", srv.Client(), &seen{})
	if asked != before {
		t.Error("the registry is asked again although the answer is kept")
	}
}
