// Package press waits for presses on the buttons in Telegram messages, and restarts the
// app a button is about. It asks Telegram for them, so nothing has to reach Chowkidar
// from outside.
package press

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"chowkidar/internal/rules"
	"chowkidar/internal/settings"
)

const (
	poll     = 25 * time.Second // how long Telegram holds a question open
	glance   = 2 * time.Second  // between looks at the settings
	pause    = time.Minute      // after an error
	telegram = "https://api.telegram.org"
)

// Key is what a button says back about an app. Telegram allows 64 bytes, and a name can
// be longer than that.
func Key(a rules.App) string {
	sum := sha256.Sum256([]byte(a.Host + "/" + a.Name))
	return "restart " + hex.EncodeToString(sum[:16])
}

// Listener waits for presses, for every Telegram agent that has its buttons on.
type Listener struct {
	Settings func() settings.Settings
	Needing  func() []rules.App // the apps that need a person now
	Restart  func(ctx context.Context, a rules.App, who string) error
	Web      http.RoundTripper
	Log      *slog.Logger

	api string // for tests
}

// Run listens until ctx ends, and follows the settings.
func (l Listener) Run(ctx context.Context) {
	if l.api == "" {
		l.api = telegram
	}
	var all sync.WaitGroup
	defer all.Wait()
	open := map[string]context.CancelFunc{}
	t := time.NewTicker(glance)
	defer t.Stop()
	for {
		wanted := l.chats()
		for token := range wanted {
			if open[token] == nil {
				mine, stop := context.WithCancel(ctx)
				open[token] = stop
				all.Go(func() { l.listen(mine, token) })
			}
		}
		for token, stop := range open {
			if wanted[token] == nil {
				stop()
				delete(open, token)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// chats lists the chats whose presses count, by the token of their bot.
func (l Listener) chats() map[string][]string {
	out := map[string][]string{}
	for _, a := range l.Settings().Agents {
		token, chat := strings.TrimSpace(a.Details["bottoken"].Reveal()), strings.TrimSpace(a.Details["chatid"].Reveal())
		if a.Service == "telegram" && !a.Off && a.Details["buttons"].Reveal() == "true" && token != "" && chat != "" {
			out[token] = append(out[token], chat)
		}
	}
	return out
}

type update struct {
	ID    int64   `json:"update_id"`
	Press *tapped `json:"callback_query"`
}

type tapped struct {
	ID   string `json:"id"`
	Data string `json:"data"`
	From struct {
		Name string `json:"first_name"`
	} `json:"from"`
	Message struct {
		Chat struct {
			ID   int64  `json:"id"`
			Name string `json:"username"`
		} `json:"chat"`
	} `json:"message"`
}

func (l Listener) listen(ctx context.Context, token string) {
	next, trouble := int64(0), false
	for ctx.Err() == nil {
		var got struct{ Result []update }
		err := l.call(
			ctx,
			token,
			"getUpdates",
			map[string]any{"offset": next, "timeout": int(poll.Seconds()), "allowed_updates": []string{"callback_query"}},
			&got,
		)
		if err != nil {
			if ctx.Err() == nil && !trouble {
				l.Log.Warn("TELEGRAM BUTTONS don't work now", "why", err)
			}
			trouble = true
			select {
			case <-ctx.Done():
			case <-time.After(pause):
			}
			continue
		}
		trouble = false
		for _, u := range got.Result {
			next = u.ID + 1
			if u.Press != nil {
				say := l.pressed(ctx, token, *u.Press)
				if err := l.call(ctx, token, "answerCallbackQuery", map[string]any{"callback_query_id": u.Press.ID, "text": say}, nil); err != nil &&
					ctx.Err() == nil {
					l.Log.Warn("TELEGRAM BUTTON not answered", "why", err)
				}
			}
		}
	}
}

// pressed acts on one press and says what came of it. Only an agent's own chat counts,
// and only while the app needs someone, so an old message can't restart a healthy app.
func (l Listener) pressed(ctx context.Context, token string, p tapped) string {
	known := false
	for _, chat := range l.chats()[token] {
		known = known || chat == strconv.FormatInt(p.Message.Chat.ID, 10) ||
			p.Message.Chat.Name != "" && strings.EqualFold(chat, "@"+p.Message.Chat.Name)
	}
	if !known {
		return "This chat doesn't have permission to do this."
	}
	for _, a := range l.Needing() {
		if Key(a) != p.Data {
			continue
		}
		if err := l.Restart(ctx, a, p.From.Name+" on Telegram"); err != nil {
			return "The action failed: " + err.Error()
		}
		return "Restarting " + a.Name + "."
	}
	return "This action is no longer needed."
}

// call asks Telegram something. Its errors never show the address, which holds the token.
func (l Listener) call(ctx context.Context, token, method string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, poll+10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.api+"/bot"+token+"/"+method, bytes.NewReader(raw))
	if err != nil {
		return errors.New("the bot token can't be used")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: l.Web}).Do(req)
	if err != nil {
		if inner := errors.Unwrap(err); inner != nil {
			return inner
		}
		return errors.New("no answer from Telegram")
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case err != nil:
		return err
	case res.StatusCode == http.StatusConflict:
		return errors.New("another application already uses this bot, so create a separate bot for Chowkidar")
	case res.StatusCode >= 300:
		return fmt.Errorf("the answer from Telegram was %d", res.StatusCode)
	case out == nil:
		return nil
	}
	return json.Unmarshal(answer, out)
}
