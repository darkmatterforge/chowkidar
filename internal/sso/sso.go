// Package sso lets people sign in through their own sign-in server, such as authentik,
// over OpenID Connect. It says who someone is; the settings say whether they may enter.
package sso

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	patience = 10 * time.Minute // for someone to finish signing in
	most     = 200              // people doing that at the same time
)

// Server is a sign-in server and what it knows Chowkidar by.
type Server struct {
	Issuer string
	ID     string
	Secret string
	Back   string   // the address it sends people back to
	Scopes []string // to ask for beside the usual ones
	Claim  string   // where it lists someone's groups
}

// Person is who the server says someone is.
type Person struct {
	Issuer  string
	Subject string // never changes, unlike a name, and is nobody else's
	Name    string // to show
	Groups  []string
}

// Client remembers who is on their way through the identity provider.
type Client struct {
	Web *http.Client

	mu   sync.Mutex
	away map[string]trip
}

type trip struct {
	nonce, proof, to string
	server           Server
	until            time.Time
}

// ErrLost means nobody with this ticket was sent out, or it took too long.
var ErrLost = errors.New("the sign-in timed out, please try again")

func (d *Client) config(ctx context.Context, s Server) (*oidc.Provider, *oauth2.Config, error) {
	p, err := oidc.NewProvider(ctx, s.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("the identity provider can't be used: %w", err)
	}
	return p, &oauth2.Config{
		ClientID:     s.ID,
		ClientSecret: s.Secret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  s.Back,
		Scopes:       append([]string{oidc.ScopeOpenID, "profile", "email"}, strings.Fields(strings.Join(s.Scopes, " "))...),
	}, nil
}

// Send starts a sign-in. ticket goes into a cookie of the browser, and address is where
// to send it. to is where the person wants to be afterwards.
func (d *Client) Send(ctx context.Context, s Server, to string) (ticket, address string, err error) {
	ctx = oidc.ClientContext(ctx, d.Web)
	_, c, err := d.config(ctx, s)
	if err != nil {
		return "", "", err
	}
	t := trip{nonce: rand.Text(), proof: oauth2.GenerateVerifier(), to: to, server: s, until: time.Now().Add(patience)}
	ticket = rand.Text()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.away == nil {
		d.away = map[string]trip{}
	}
	for k, old := range d.away {
		if time.Now().After(old.until) || len(d.away) >= most {
			delete(d.away, k)
		}
	}
	d.away[ticket] = t
	return ticket, c.AuthCodeURL(ticket, oidc.Nonce(t.nonce), oauth2.S256ChallengeOption(t.proof)), nil
}

// Welcome finishes a sign-in with the code the server gave the browser.
func (d *Client) Welcome(ctx context.Context, ticket, code string) (who Person, to string, err error) {
	d.mu.Lock()
	t, ok := d.away[ticket]
	delete(d.away, ticket) // it is good for once
	d.mu.Unlock()
	if !ok || time.Now().After(t.until) {
		return Person{}, "", ErrLost
	}
	ctx = oidc.ClientContext(ctx, d.Web)
	p, c, err := d.config(ctx, t.server)
	if err != nil {
		return Person{}, "", err
	}
	token, err := c.Exchange(ctx, code, oauth2.VerifierOption(t.proof))
	if err != nil {
		var no *oauth2.RetrieveError
		if errors.As(err, &no) {
			return Person{}, "", fmt.Errorf("the identity provider refused: %s", cmp.Or(no.ErrorCode, "are the client ID and secret right?"))
		}
		return Person{}, "", errors.New("the identity provider didn't answer")
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := p.VerifierContext(ctx, &oidc.Config{ClientID: t.server.ID}).Verify(ctx, raw)
	if err != nil || id.Nonce != t.nonce {
		return Person{}, "", errors.New("the identity provider's answer can't be trusted")
	}
	who, found, err := person(id, t.server)
	if err != nil {
		return Person{}, "", err
	}
	if !found {
		who.Groups = askGroups(ctx, p, token, id.Subject, t.server.Claim)
	}
	return who, t.to, nil
}

// person reads who it is. found says whether there was a list of groups at all.
func person(id *oidc.IDToken, s Server) (who Person, found bool, err error) {
	var c struct {
		User  string `json:"preferred_username"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	all := map[string]any{}
	if err := errors.Join(id.Claims(&c), id.Claims(&all)); err != nil {
		return Person{}, false, errors.New("the identity provider's answer can't be read")
	}
	groups, found := groupsIn(all, s.Claim)
	return Person{
		Issuer:  s.Issuer,
		Subject: id.Subject,
		Name:    cmp.Or(c.User, cmp.Or(c.Name, cmp.Or(c.Email, id.Subject))),
		Groups:  groups,
	}, found, nil
}

// askGroups looks for the groups in the second place a server can keep them. Without them
// a person can still come in, as someone new.
func askGroups(ctx context.Context, p *oidc.Provider, token *oauth2.Token, subject, claim string) []string {
	info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(token))
	all := map[string]any{}
	if err != nil || info.Subject != subject || info.Claims(&all) != nil {
		return nil
	}
	groups, _ := groupsIn(all, claim)
	return groups
}

// groupsIn finds the groups under a name, or along a path such as realm_access.roles.
func groupsIn(claims map[string]any, claim string) (groups []string, found bool) {
	v, ok := claims[claim]
	if !ok {
		head, rest, nested := strings.Cut(claim, ".")
		inner, isMap := claims[head].(map[string]any)
		if !nested || !isMap {
			return nil, false
		}
		return groupsIn(inner, rest)
	}
	switch v := v.(type) {
	case string:
		return []string{v}, true
	case []any:
		for _, one := range v {
			if name, ok := one.(string); ok {
				groups = append(groups, name)
			}
		}
	}
	return groups, true
}
