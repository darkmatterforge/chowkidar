package press

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
)

func TestAPressRestartsOnlyWhatNeedsItFromItsOwnChat(t *testing.T) {
	sonarr := rules.App{Host: "local", Name: "sonarr"}
	press := func(id int, chat, data string) string {
		return `{"update_id":` + string(
			rune('0'+id),
		) + `,"callback_query":{"id":"q` + string(
			rune('0'+id),
		) + `","data":"` + data + `","from":{"first_name":"Ashish"},"message":{"chat":{"id":` + chat + `}}}}`
	}
	updates := make(chan string, 1)
	updates <- press(1, "-7", Key(sonarr)) + "," + press(2, "-8", Key(sonarr)) + "," + press(3, "-7", Key(rules.App{Host: "local", Name: "plex"}))
	answers := make(chan string, 9)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			select {
			case u := <-updates:
				_, _ = io.WriteString(w, `{"ok":true,"result":[`+u+`]}`)
			case <-r.Context().Done():
			case <-time.After(50 * time.Millisecond):
				_, _ = io.WriteString(w, `{"ok":true,"result":[]}`)
			}
			return
		}
		var in struct {
			ID   string `json:"callback_query_id"`
			Text string
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		answers <- in.ID + ": " + in.Text
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	var did []string
	s := settings.Settings{
		Agents: []settings.Agent{
			{ID: "a", Service: "telegram", Details: map[string]secret.Text{"bottoken": "T", "chatid": "-7", "buttons": "true"}},
		},
	}
	l := Listener{
		Settings: func() settings.Settings { return s }, Needing: func() []rules.App { return []rules.App{sonarr} },
		Restart: func(_ context.Context, a rules.App, who string) error {
			did = append(did, a.Name+" by "+who)
			return nil
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), api: srv.URL,
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { l.Run(ctx); close(done) }()
	for _, want := range []string{"q1: Restarting sonarr.", "q2: This chat doesn't have permission to do this.", "q3: This action is no longer needed."} {
		if got := <-answers; got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	stop()
	<-done
	if len(did) != 1 || did[0] != "sonarr by Ashish on Telegram" {
		t.Error(did)
	}
}

func TestNobodyListensUnlessAsked(t *testing.T) {
	l := Listener{Settings: func() settings.Settings {
		return settings.Settings{
			Agents: []settings.Agent{{Service: "telegram", Details: map[string]secret.Text{"bottoken": "T", "chatid": "1"}}},
		}
	}}
	if len(l.chats()) != 0 {
		t.Error("the buttons are off")
	}
}
