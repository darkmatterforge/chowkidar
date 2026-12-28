package web

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"chowkidar/internal/settings"
)

// signInServer is a stand-in for authentik: it lets everyone through at once, as the
// person it was made with.
func signInServer(t *testing.T, person map[string]any) *httptest.Server {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	enc := func(v any) string { raw, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(raw) }
	b64 := base64.RawURLEncoding.EncodeToString
	var srv *httptest.Server
	asked := url.Values{}
	mux := http.NewServeMux()
	say := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		say(
			w,
			map[string]any{
				"issuer":                                srv.URL,
				"authorization_endpoint":                srv.URL + "/ask",
				"token_endpoint":                        srv.URL + "/token",
				"jwks_uri":                              srv.URL + "/keys",
				"id_token_signing_alg_values_supported": []string{"RS256"},
			},
		)
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		say(
			w,
			map[string]any{
				"keys": []any{
					map[string]string{
						"kty": "RSA",
						"alg": "RS256",
						"use": "sig",
						"kid": "k",
						"n":   b64(key.N.Bytes()),
						"e":   b64(big.NewInt(int64(key.E)).Bytes()),
					},
				},
			},
		)
	})
	mux.HandleFunc("/ask", func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query()
		http.Redirect(w, r, asked.Get("redirect_uri")+"?code=C&state="+url.QueryEscape(asked.Get("state")), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "C" || b64(sum[:]) != asked.Get("code_challenge") {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		claims := map[string]any{
			"iss":   srv.URL,
			"sub":   "1",
			"aud":   "chowkidar",
			"exp":   time.Now().Add(time.Hour).Unix(),
			"iat":   time.Now().Unix(),
			"nonce": asked.Get("nonce"),
		}
		for k, v := range person {
			claims[k] = v
		}
		text := enc(map[string]string{"alg": "RS256", "kid": "k"}) + "." + enc(claims)
		hash := sha256.Sum256([]byte(text))
		sign, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
		say(w, map[string]any{"access_token": "A", "token_type": "Bearer", "id_token": text + "." + b64(sign)})
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// useSSO turns it on. admins are the groups there whose people may do everything here.
func (r *rig) useSSO(issuer, newcomer string, admins ...string) {
	r.t.Helper()
	err := r.keep.Change(r.t.Context(), func(s *settings.Settings) error {
		s.SignIn.SSO = settings.SSO{On: true, Name: "authentik", Issuer: issuer, ClientID: "chowkidar", Secret: "hush", Newcomer: newcomer,
			Roles: map[string][]string{settings.MayAll: admins}}
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

func TestSingleSignOnMakesAnAccountWithTheRightRole(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.want(200, "ok", "POST", "/api/sign-out", "")
	person := map[string]any{"preferred_username": "Admins", "groups": []string{"family"}}
	idp := signInServer(t, person)

	r.useSSO(idp.URL, "", "admins") // someone who calls themselves Admins isn't in that group
	r.want(200, `"sso":"authentik"`, "GET", "/api/hello", "")
	r.want(403, "have access to Chowkidar", "GET", "/api/sso/start", "")
	r.want(401, "Sign in", "GET", "/api/apps", "")
	if n := len(r.keep.Get().SignIn.People); n != 1 {
		t.Errorf("%d people, but nobody new came in", n)
	}

	r.useSSO(idp.URL, settings.MayLook, "admins")
	r.want(200, "url=/apps/local/plex", "GET", "/api/sso/start?to=/apps/local/plex", "")
	r.want(200, `"may":"look"`, "GET", "/api/hello", "")
	r.want(200, "plex", "GET", "/api/apps", "")
	r.want(403, "have permission", "POST", "/api/act", `{"host":"local","app":"plex","action":"restart"}`)

	person["preferred_username"], person["groups"] = "Boss", []string{"family", "admins"}
	r.want(200, "Signed in", "GET", "/api/sso/start", "")
	r.want(200, `"may":"everything"`, "GET", "/api/hello", "")
	r.want(200, "ok", "POST", "/api/act", `{"host":"local","app":"plex","action":"restart"}`)
	<-r.did
	r.want(200, "asked for by Boss", "GET", "/api/history", "")
	if in := r.keep.Get().SignIn; len(in.People) != 2 || in.People[1].Name != "Boss" || in.People[1].May != settings.MayAll ||
		!in.People[1].Linked {
		t.Errorf("the same person, with a new name and group: %+v", in.People)
	}

	r.useSSO(idp.URL, "", "others") // no longer linked, out at once
	r.want(401, "Sign in", "GET", "/api/apps", "")
}

func TestSingleSignOnJoinsTheAccountWithAPassword(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.want(200, "ok", "POST", "/api/sign-out", "")
	r.useSSO(signInServer(t, map[string]any{"preferred_username": "Ashish", "groups": []string{"admins"}}).URL, "", "admins")
	r.want(200, "Signed in", "GET", "/api/sso/start", "")
	r.want(200, `"password":true`, "GET", "/api/hello", "")
	if people := r.keep.Get().SignIn.People; len(people) != 1 || people[0].Subject == "" {
		t.Errorf("%+v", people)
	}
	r.want(200, "ok", "POST", "/api/sign-out", "")
	r.want(200, "ok", "POST", "/api/sign-in", good)
}

func TestSomeoneTurnedOffStaysOut(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	r.want(200, "ok", "POST", "/api/sign-out", "")
	r.useSSO(signInServer(t, map[string]any{"name": "Guest"}).URL, settings.MayLook)
	r.want(200, "Signed in", "GET", "/api/sso/start", "")
	r.want(400, "use a password", "POST", "/api/password", `{"now":"x","next":"long enough"}`)
	_ = r.keep.Change(t.Context(), func(s *settings.Settings) error { s.SignIn.People[1].Off = true; return nil })
	r.want(401, "Sign in", "GET", "/api/apps", "")
	r.want(403, "have access to Chowkidar", "GET", "/api/sso/start", "")
}

func TestSingleSignOnCantBeForged(t *testing.T) {
	r := newRig(t)
	r.want(404, "isn't configured", "GET", "/api/sso/start", "")
	r.want(403, "started in another browser", "GET", "/api/sso/back?code=C&state=S", "")
	for to, want := range map[string]string{"/settings": "/settings", "//evil.example": "/", "https://evil.example": "/", `/\evil.example`: "/", "javascript:alert(1)": "/", "": "/"} {
		if got := local(to); got != want {
			t.Errorf("%q goes to %q", to, got)
		}
	}
}

func TestAKeyDoesOnlyWhatItMay(t *testing.T) {
	r := newRig(t)
	r.want(200, "ok", "POST", "/api/sign-in", good)
	key := func(may string) string {
		var out struct{ Key string }
		_ = json.Unmarshal(
			[]byte(r.want(200, "chowkidar_", "POST", "/api/keys", `{"name":"Home Assistant `+may+`","may":"`+may+`"}`)),
			&out,
		)
		return "Bearer " + out.Key
	}
	look, act := key("look"), key("act")
	r.want(400, "may do", "POST", "/api/keys", `{"name":"x","may":"everything"}`)
	saved := r.want(200, "Home Assistant look", "GET", "/api/settings", "")
	if strings.Contains(saved, hashed(strings.TrimPrefix(look, "Bearer "))) {
		t.Error("the page gets the hash of a key")
	}
	r.want(200, "ok", "POST", "/api/sign-out", "")

	const restart = `{"host":"local","app":"plex","action":"restart"}`
	r.want(200, "plex", "GET", "/api/apps", "", "Authorization", look)
	r.want(403, "have permission", "POST", "/api/act", restart, "Authorization", look)
	r.want(200, "ok", "POST", "/api/act", restart, "Authorization", act)
	<-r.did
	r.want(200, "asked for by the key Home Assistant act", "GET", "/api/history", "", "Authorization", look)
	for _, path := range []string{"/api/settings", "/api/backup"} {
		r.want(403, "have permission", "GET", path, "", "Authorization", act)
	}
	r.want(401, "Sign in", "GET", "/api/apps", "", "Authorization", "Bearer wrong")

	// A form can drop a key, but never add one.
	n := settings.Settings{
		SignIn: settings.SignIn{Keys: []settings.Key{r.keep.Get().SignIn.Keys[1], {ID: "mine", Name: "forged", May: "act"}}},
	}
	n.KeepSecrets(r.keep.Get())
	if len(n.SignIn.Keys) != 1 || n.SignIn.Keys[0].Hash == "" {
		t.Errorf("%+v", n.SignIn.Keys)
	}
}
