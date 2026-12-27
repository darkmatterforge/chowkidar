package web

import (
	"encoding/json"
	"net/http/cookiejar"
	"strings"
	"testing"

	"chowkidar/internal/settings"
)

// addPerson does what the page does: it saves the settings with one more person in them.
func (r *rig) addPerson(code int, holds string, p map[string]any) {
	r.t.Helper()
	var got struct {
		Settings map[string]any
		Version  int
	}
	_ = json.Unmarshal([]byte(r.want(200, "", "GET", "/api/settings", "")), &got)
	in := got.Settings["signIn"].(map[string]any)
	people := in["people"].([]any)
	for i, old := range people {
		if old.(map[string]any)["id"] == p["id"] {
			people[i], p = p, nil
			break
		}
	}
	if p != nil {
		people = append(people, p)
	}
	in["people"] = people
	raw, _ := json.Marshal(map[string]any{"settings": got.Settings, "version": got.Version})
	r.want(code, holds, "PUT", "/api/settings", string(raw))
}

func TestEveryoneDoesOnlyWhatTheirGroupMay(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.addPerson(400, "at least 8", map[string]any{"id": "p2", "name": "Guest", "group": settings.Readers, "password": "short"})
	r.addPerson(400, "Guest needs a password", map[string]any{"id": "p2", "name": "Guest", "group": settings.Readers})
	r.addPerson(400, "already in use", map[string]any{"id": "p2", "name": "ASHISH", "group": settings.Readers, "password": "long enough"})
	r.addPerson(200, "Guest", map[string]any{"id": "p2", "name": "Guest", "group": settings.Readers, "password": "long enough"})
	admin := r.client.Jar

	r.client.Jar, _ = cookiejar.New(nil)
	guest := r.client.Jar
	r.want(200, "ok", "POST", "/api/sign-in", `{"user":"guest","password":"long enough"}`)
	r.want(200, `"name":"Guest","may":"look"`, "GET", "/api/hello", "")
	for _, path := range []string{"/api/apps", "/api/history", "/api/alerts", "/api/uptime"} {
		r.want(200, "", "GET", path, "")
	}
	seen := r.want(200, "Media", "GET", "/api/settings", "")
	for _, hidden := range []string{"Guest", "ashish", "beat-token", "/var/run", `"name":"db"`} {
		if strings.Contains(seen, hidden) {
			t.Errorf("someone who only looks gets to see %q", hidden)
		}
	}
	for _, not := range [][2]string{{"POST", "/api/act"}, {"POST", "/api/pause"}, {"POST", "/api/update"}, {"PUT", "/api/settings"}, {"POST", "/api/keys"}, {"GET", "/api/backup"}, {"DELETE", "/api/history"}, {"POST", "/api/try/script"}} {
		r.want(403, "have permission", not[0], not[1], `{}`)
	}
	r.want(200, "ok", "POST", "/api/password", `{"now":"long enough","next":"even longer"}`)

	// what the group may do counts at once, and a new password signs the person out
	r.client.Jar = admin
	r.addPerson(200, "", map[string]any{"id": "p2", "name": "Guest", "group": settings.Admins})
	r.client.Jar = guest
	r.want(200, `"may":"everything"`, "GET", "/api/hello", "")
	r.client.Jar = admin
	r.addPerson(200, "", map[string]any{"id": "p2", "name": "Guest", "group": settings.Readers, "password": "from the admin"})
	r.want(200, `"may":"everything"`, "GET", "/api/hello", "")
	r.client.Jar = guest
	r.want(401, "Sign in", "GET", "/api/apps", "")
}

func TestAFormCantForgeAPerson(t *testing.T) {
	old := settings.Defaults()
	old.SignIn.People = []settings.Person{
		settings.Owner("me", "hash"),
		{ID: "x", Name: "Ann", Group: settings.Readers, Issuer: "https://id", Subject: "7", Linked: true},
	}
	n := old
	n.SignIn.People = []settings.Person{
		{ID: old.SignIn.People[0].ID, Name: "me", Issuer: "https://evil"},
		{ID: "x", Name: "Ann", Group: settings.Admins, Linked: true},
		{ID: "new", Issuer: "https://id", Linked: true},
	}
	n.KeepSecrets(old)
	me, ann, fresh := n.SignIn.People[0], n.SignIn.People[1], n.SignIn.People[2]
	if me.Issuer != "" || me.Hash != "hash" || ann.Subject != "7" || ann.Linked || fresh.Issuer != "" || fresh.Linked ||
		fresh.Made.IsZero() {
		t.Errorf("%+v", n.SignIn.People)
	}
}
