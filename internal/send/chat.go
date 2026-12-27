package send

import (
	"context"
	"errors"
	"html"
	"net/http"
	"strconv"
	"strings"
)

// telegram sends through a bot, and can change what it sent.
type telegram struct {
	details
	web *http.Client
	api string
}

func (t telegram) body(m Message) map[string]any {
	text := "<b>" + html.EscapeString(m.Title) + "</b>"
	if m.Text != "" {
		text += "\n" + html.EscapeString(m.Text)
	}
	b := map[string]any{
		"chat_id":              t.get("chatid"),
		"text":                 text,
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	var row []map[string]string
	switch {
	case m.Press != "" && t.yes("buttons"):
		row = append(row, map[string]string{"text": restartIt, "callback_data": m.Press})
	case m.Restart != "":
		row = append(row, map[string]string{"text": restartIt, "url": m.Restart})
	}
	if m.Link != "" {
		row = append(row, map[string]string{"text": openIt, "url": m.Link})
	}
	if row != nil {
		b["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{row}}
	}
	return b
}

func (t telegram) call(ctx context.Context, method string, body map[string]any) (string, error) {
	var out struct {
		Result struct {
			ID int64 `json:"message_id"`
		}
	}
	err := call(ctx, t.web, http.MethodPost, t.api+"/bot"+t.get("bottoken")+"/"+method, body, nil, &out)
	return strconv.FormatInt(out.Result.ID, 10), err
}

func (t telegram) Post(ctx context.Context, m Message) (string, error) {
	b := t.body(m)
	if id, err := strconv.Atoi(t.get("threadid")); err == nil {
		b["message_thread_id"] = id
	}
	b["disable_notification"] = t.yes("silent")
	return t.call(ctx, "sendMessage", b)
}

func (t telegram) Edit(ctx context.Context, ref string, m Message) error {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil {
		return ErrNoEdit
	}
	b := t.body(m)
	b["message_id"] = id
	_, err = t.call(ctx, "editMessageText", b)
	var no StatusError
	if errors.As(err, &no) && no.Code == http.StatusBadRequest {
		if strings.Contains(no.Said, "not modified") {
			return nil
		}
		return ErrNoEdit // too old, or deleted
	}
	return err
}

// discord sends through a channel's webhook, and can change what it sent.
type discord struct {
	details
	web *http.Client
}

var colours = map[Tone]int{Info: 0x9db8ff, Good: 0x3fa08e, Bad: 0xff3d6e}

func (d discord) body(m Message) map[string]any {
	embed := map[string]any{"title": m.Title, "description": m.Text, "color": colours[m.Tone]}
	if m.Restart != "" {
		embed["description"] = strings.TrimSpace(m.Text + "\n\n[" + restartIt + "](" + m.Restart + ")")
	}
	if m.Link != "" {
		embed["url"] = m.Link
	}
	return map[string]any{"embeds": []any{embed}, "allowed_mentions": map[string]any{"parse": []string{}}}
}

func (d discord) Post(ctx context.Context, m Message) (string, error) {
	var out struct{ ID string }
	err := call(ctx, d.web, http.MethodPost, d.get("webhookurl")+"?wait=true", d.body(m), nil, &out)
	return out.ID, err
}

func (d discord) Edit(ctx context.Context, ref string, m Message) error {
	err := call(ctx, d.web, http.MethodPatch, d.get("webhookurl")+"/messages/"+ref, d.body(m), nil, nil)
	var no StatusError
	if errors.As(err, &no) && no.Code == http.StatusNotFound {
		return ErrNoEdit
	}
	return err
}

// slack sends through an incoming webhook, whose messages are final.
type slack struct {
	noEdit
	details
	web *http.Client
}

func (s slack) Post(ctx context.Context, m Message) (string, error) {
	safe := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	text := "*" + safe.Replace(m.Title) + "*\n" + safe.Replace(m.Text)
	for _, l := range m.links() {
		text += "\n<" + l.to + "|" + l.name + ">"
	}
	b := map[string]any{"text": text}
	for field, key := range map[string]string{"username": "username", "iconemoji": "icon_emoji", "channel": "channel"} {
		if v := s.get(field); v != "" {
			b[key] = v
		}
	}
	return "", call(ctx, s.web, http.MethodPost, s.get("webhookurl"), b, nil, nil)
}
