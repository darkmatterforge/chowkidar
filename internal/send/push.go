package send

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
)

// ntfy publishes to a topic on ntfy.sh or your own server.
type ntfy struct {
	noEdit
	details
	web *http.Client
}

func (n ntfy) Post(ctx context.Context, m Message) (string, error) {
	b := map[string]any{
		"topic":   n.get("topic"),
		"title":   m.Title,
		"message": m.Text,
		"tags":    []string{map[Tone]string{Info: "information_source", Good: "white_check_mark", Bad: "rotating_light"}[m.Tone]},
	}
	if p, err := strconv.Atoi(n.get("priority")); err == nil {
		b["priority"] = p
	}
	if v := n.get("iconUrl"); v != "" {
		b["icon"] = v
	}
	if m.Link != "" {
		b["click"] = m.Link
	}
	if m.Restart != "" {
		b["actions"] = []map[string]string{{"action": "view", "label": restartIt, "url": m.Restart}}
	}
	auth := map[string]string{}
	switch n.get("authMethod") {
	case "userpass":
		auth["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(n.get("username")+":"+n.get("password")))
	case "token":
		auth["Authorization"] = "Bearer " + n.get("token")
	}
	return "", call(ctx, n.web, http.MethodPost, webURL(n.get("host")), b, auth, nil)
}

// gotify sends to your own Gotify server.
type gotify struct {
	noEdit
	details
	web *http.Client
}

func (g gotify) Post(ctx context.Context, m Message) (string, error) {
	text := m.Text
	if m.Restart != "" {
		text += "\n" + restartIt + ": " + m.Restart
	}
	b := map[string]any{"title": m.Title, "message": text, "priority": map[Tone]int{Info: 2, Good: 4, Bad: 8}[m.Tone]}
	if m.Link != "" {
		b["extras"] = map[string]any{"client::notification": map[string]any{"click": map[string]string{"url": m.Link}}}
	}
	return "", call(
		ctx,
		g.web,
		http.MethodPost,
		webURL(g.get("host"))+"/message",
		b,
		map[string]string{"X-Gotify-Key": g.get("token")},
		nil,
	)
}

// pushover sends to phones through Pushover.
type pushover struct {
	noEdit
	details
	web *http.Client
	api string
}

func (p pushover) Post(ctx context.Context, m Message) (string, error) {
	title := m.Title
	text := m.Text
	if own := p.get("title"); own != "" {
		title, text = own, m.Title+"\n"+m.Text
	}
	if text == "" {
		text = m.Title
	}
	b := map[string]any{"token": p.get("token"), "user": p.get("user"), "title": title, "message": text}
	for _, k := range []string{"device", "sound"} {
		if v := p.get(k); v != "" {
			b[k] = v
		}
	}
	const emergency = 2
	if n, err := strconv.Atoi(p.get("priority")); err == nil {
		if n == emergency && m.Tone != Bad {
			n = 0 // nobody should have to confirm good news
		}
		b["priority"] = n
		if n == emergency {
			b["retry"], b["expire"] = 60, 3600
			if ttl, err := strconv.Atoi(p.get("ttl")); err == nil && ttl > 0 {
				b["expire"] = min(ttl, 10800) // the longest Pushover allows
			}
		}
	}
	if m.Restart != "" {
		b["url"], b["url_title"] = m.Restart, restartIt // it has room for one
	} else if m.Link != "" {
		b["url"], b["url_title"] = m.Link, openIt
	}
	return "", call(ctx, p.web, http.MethodPost, p.api+"/1/messages.json", b, nil, nil)
}

// webhook sends plain JSON to any address.
type webhook struct {
	noEdit
	details
	web *http.Client
}

func (w webhook) Post(ctx context.Context, m Message) (string, error) {
	b := map[string]string{
		"title":   m.Title,
		"message": m.Text,
		"type":    map[Tone]string{Info: "info", Good: "success", Bad: "failure"}[m.Tone],
		"link":    m.Link,
		"restart": m.Restart,
	}
	return "", call(ctx, w.web, http.MethodPost, w.get("url"), b, nil, nil)
}
