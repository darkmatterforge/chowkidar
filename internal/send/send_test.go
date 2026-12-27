package send

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/secret"
)

type got struct {
	method, path, auth string
	body               map[string]any
}

// server records each call and gives the same answer every time.
func server(t *testing.T, code int, answer string) (*httptest.Server, *[]got) {
	t.Helper()
	var calls []got
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g := got{method: r.Method, path: r.URL.RequestURI(), auth: r.Header.Get("Authorization") + r.Header.Get("X-Gotify-Key")}
		_ = json.NewDecoder(r.Body).Decode(&g.body)
		calls = append(calls, g)
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

var bad = Message{Title: "sonarr needs you", Text: "3 restarts didn't help <b>", Link: "https://c.example/apps/sonarr", Tone: Bad}

func TestTheRestartButton(t *testing.T) {
	srv, calls := server(t, 200, `{"id":"77","result":{"message_id":42}}`)
	m, hook := bad, secret.Text(srv.URL)
	m.Restart, m.Press = bad.Link+"?do=restart", "restart abc"
	for want, s := range map[string]Service{
		`"callback_data":"restart abc"`:            telegram{details{"buttons": "true"}, srv.Client(), srv.URL},
		`"text":"Restart it","url":"` + m.Restart:  telegram{details{}, srv.Client(), srv.URL},
		`[Restart it](` + m.Restart + `)`:          discord{details{"webhookurl": hook}, srv.Client()},
		`|Restart it>`:                             slack{noEdit{}, details{"webhookurl": hook}, srv.Client()},
		`"label":"Restart it","url":"` + m.Restart: ntfy{noEdit{}, details{"host": hook}, srv.Client()},
		`Restart it: ` + m.Restart:                 gotify{noEdit{}, details{"host": hook}, srv.Client()},
		`"url_title":"Restart it"`:                 pushover{noEdit{}, details{}, srv.Client(), srv.URL},
		`"restart":"` + m.Restart:                  webhook{noEdit{}, details{"url": hook}, srv.Client()},
	} {
		if _, err := s.Post(t.Context(), m); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal((*calls)[len(*calls)-1].body)
		if got := strings.NewReplacer(`\u003e`, ">", `\u003c`, "<", `\u0026`, "&").Replace(string(raw)); !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

func TestEachService(t *testing.T) {
	srv, calls := server(t, 200, `{"id":"77","result":{"message_id":42}}`)
	for _, tc := range []struct {
		name   string
		s      Service
		ref    string
		path   string
		auth   string
		fields map[string]string
	}{
		{"telegram", telegram{details{"bottoken": "T", "chatid": "-1", "threadid": "5", "silent": "true"}, srv.Client(), srv.URL}, "42", "/botT/sendMessage", "",
			map[string]string{"chat_id": "-1", "message_thread_id": "5", "disable_notification": "true", "text": "<b>sonarr needs you</b>\n3 restarts didn&#39;t help &lt;b&gt;"}},
		{"discord", discord{details{"webhookurl": secret.Text(srv.URL + "/hook")}, srv.Client()}, "77", "/hook?wait=true", "", nil},
		{"slack", slack{noEdit{}, details{"webhookurl": secret.Text(srv.URL + "/slack"), "channel": "#ops"}, srv.Client()}, "", "/slack", "",
			map[string]string{"channel": "#ops", "text": "*sonarr needs you*\n3 restarts didn't help &lt;b&gt;\n<https://c.example/apps/sonarr|Open it>"}},
		{"ntfy with a token", ntfy{noEdit{}, details{"host": secret.Text(srv.URL), "topic": "home", "priority": "5", "authMethod": "token", "token": "K"}, srv.Client()}, "", "/", "Bearer K",
			map[string]string{"topic": "home", "priority": "5", "click": bad.Link}},
		{"ntfy with a password", ntfy{noEdit{}, details{"host": secret.Text(srv.URL), "topic": "home", "authMethod": "userpass", "username": "u", "password": "p"}, srv.Client()}, "", "/", "Basic dTpw", nil},
		{"gotify", gotify{noEdit{}, details{"host": secret.Text(srv.URL), "token": "G"}, srv.Client()}, "", "/message", "G", map[string]string{"priority": "8"}},
		{"pushover", pushover{noEdit{}, details{"user": "U", "token": "P", "priority": "2", "ttl": "99999", "sound": "siren"}, srv.Client(), srv.URL}, "", "/1/messages.json", "",
			map[string]string{"user": "U", "sound": "siren", "priority": "2", "retry": "60", "expire": "10800"}},
		{"webhook", webhook{noEdit{}, details{"url": secret.Text(srv.URL + "/any")}, srv.Client()}, "", "/any", "", map[string]string{"type": "failure", "title": bad.Title}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*calls = nil
			ref, err := tc.s.Post(t.Context(), bad)
			if err != nil || ref != tc.ref {
				t.Fatalf("ref=%q err=%v", ref, err)
			}
			g := (*calls)[0]
			if g.path != tc.path || g.auth != tc.auth {
				t.Errorf("went to %q as %q", g.path, g.auth)
			}
			for k, want := range tc.fields {
				if v := fmt.Sprint(g.body[k]); v != want {
					t.Errorf("%s=%q, want %q", k, v, want)
				}
			}
		})
	}
}

func TestEditing(t *testing.T) {
	srv, calls := server(t, 200, `{}`)
	d := discord{details{"webhookurl": secret.Text(srv.URL + "/hook")}, srv.Client()}
	if err := d.Edit(t.Context(), "77", bad); err != nil || (*calls)[0].path != "/hook/messages/77" || (*calls)[0].method != "PATCH" {
		t.Errorf("%v %+v", err, *calls)
	}
	tg := telegram{details{"bottoken": "T", "chatid": "1"}, srv.Client(), srv.URL}
	if err := tg.Edit(t.Context(), "42", bad); err != nil || (*calls)[1].path != "/botT/editMessageText" {
		t.Errorf("%v %+v", err, *calls)
	}
	for answer, want := range map[string]error{`message is not modified`: nil, `message can't be edited`: ErrNoEdit} {
		srv, _ := server(t, 400, answer)
		tg.web, tg.api = srv.Client(), srv.URL
		if err := tg.Edit(t.Context(), "42", bad); !errors.Is(err, want) {
			t.Errorf("%s: %v", answer, err)
		}
	}
	if err := (webhook{}).Edit(t.Context(), "", bad); !errors.Is(err, ErrNoEdit) {
		t.Error(err)
	}
}

func TestTroubleIsClearAndKeepsSecrets(t *testing.T) {
	srv, _ := server(t, 429, "")
	tg := telegram{details{"bottoken": "hunter2", "chatid": "1"}, srv.Client(), srv.URL}
	var busy BusyError
	if _, err := tg.Post(t.Context(), bad); !errors.As(err, &busy) || busy.After != 7*time.Second {
		t.Error(err)
	}
	srv.Close()
	for _, api := range []string{srv.URL, "ht tp://broken"} {
		tg.api = api
		if _, err := tg.Post(t.Context(), bad); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("an error must not show the token: %v", err)
		}
	}
	if _, err := New("telegram", map[string]secret.Text{"bottoken": "x"}, nil); err == nil || err.Error() != "chatid is missing" {
		t.Error(err)
	}
	if _, err := New("pigeon", nil, nil); err == nil {
		t.Error("an unknown service must be refused")
	}
}

func TestNew(t *testing.T) {
	all := map[string]secret.Text{
		"bottoken":   "x",
		"chatid":     "x",
		"webhookurl": "x",
		"host":       "x",
		"topic":      "x",
		"token":      "x",
		"user":       "x",
		"url":        "x",
		"to":         "x",
	}
	for _, s := range []string{"telegram", "discord", "slack", "ntfy", "gotify", "pover", "webhook", "mailto"} {
		if _, err := New(s, all, nil); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
}

// mailbox is a mail server that accepts one mail and hands it over.
func mailbox(t *testing.T) (port string, mail <-chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	out := make(chan string, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		in, all, data := bufio.NewScanner(c), "", false
		say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
		say("220 hello")
		for in.Scan() {
			line := in.Text()
			all += line + "\n"
			switch {
			case data && line == ".":
				data = false
				say("250 ok")
				out <- all
			case data:
			case line == "DATA":
				data = true
				say("354 go")
			case line == "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	_, port, _ = net.SplitHostPort(l.Addr().String())
	return port, out
}

const testKey = `-----BEGIN PRIVATE KEY-----
MC4CAQAwBQYDK2VwBCIEIJ+DYvh6SEqVTm50DFtMDoQikTmiCqirVv9mWG9qfSnF
-----END PRIVATE KEY-----`

func TestEmail(t *testing.T) {
	port, box := mailbox(t)
	e := email{noEdit{}, details{
		"host": "127.0.0.1", "port": secret.Text(port), "from": "Chowkidar <alerts@example.com>", "to": "me@example.com, you@example.com", "bcc": "quiet@example.com",
		"customSubject": "Home: {{NAME}}", "dkimKey": testKey, "dkimDomain": "example.com", "dkimSelector": "s1",
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := e.Post(ctx, Message{Title: "sonarr is fine", Text: "Größe\nline two", Tone: Good}); err != nil {
		t.Fatal(err)
	}
	m := <-box
	for _, want := range []string{"MAIL FROM:<alerts@example.com>", "RCPT TO:<you@example.com>", "RCPT TO:<quiet@example.com>", "Subject: Home: sonarr is fine", "Gr=C3=B6=C3=9Fe", "DKIM-Signature:", "d=example.com"} {
		if !strings.Contains(m, want) {
			t.Errorf("no %q in:\n%s", want, m)
		}
	}
	if strings.Contains(m, "Bcc") {
		t.Error("hidden recipients must stay hidden")
	}
}

func TestEmailNeverSendsAPasswordInTheOpen(t *testing.T) {
	port, _ := mailbox(t)
	e := email{
		noEdit{},
		details{"host": "localhost.example", "port": secret.Text(port), "to": "me@example.com", "username": "u", "password": "hunter2"},
	}
	e.details["host"] = "127.0.0.1"
	e.details["tls"] = "starttls"
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := e.Post(ctx, bad); err == nil {
		t.Error("a server without encryption must be refused when STARTTLS is asked for")
	}
}
