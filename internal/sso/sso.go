// Package sso lets people sign in through their own sign-in server, such as authentik,
// over OpenID Connect. It says who someone is; the settings say whether they may enter.
package sso

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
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
	Back   string // the address it sends people back to
}

// Person is who the server says someone is.
type Person struct {
	Name string   // to show
	Is   []string // every name, address and group they can be listed by
}

// Desk remembers who is on their way through the sign-in server.
type Desk struct {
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
var ErrLost = errors.New("that sign-in took too long, so please try again")

func (d *Desk) config(ctx context.Context, s Server) (*oidc.Provider, *oauth2.Config, error) {
	p, err := oidc.NewProvider(ctx, s.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("the sign-in server can't be used: %w", err)
	}
	return p, &oauth2.Config{ClientID: s.ID, ClientSecret: s.Secret, Endpoint: p.Endpoint(), RedirectURL: s.Back, Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}, nil
}

// Send starts a sign-in. ticket goes into a cookie of the browser, and address is where
// to send it. to is where the person wants to be afterwards.
func (d *Desk) Send(ctx context.Context, s Server, to string) (ticket, address string, err error) {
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
func (d *Desk) Welcome(ctx context.Context, ticket, code string) (who Person, to string, err error) {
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
			return Person{}, "", fmt.Errorf("the sign-in server refused: %s", or(no.ErrorCode, "are the client ID and secret right?"))
		}
		return Person{}, "", errors.New("the sign-in server didn't answer")
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := p.VerifierContext(ctx, &oidc.Config{ClientID: t.server.ID}).Verify(ctx, raw)
	if err != nil || id.Nonce != t.nonce {
		return Person{}, "", errors.New("the sign-in server's answer can't be trusted")
	}
	who, err = person(id)
	return who, t.to, err
}

// person reads who it is. An address counts only when the server has checked it, because
// anyone can type one.
func person(id *oidc.IDToken) (Person, error) {
	var c struct {
		User     string   `json:"preferred_username"`
		Name     string   `json:"name"`
		Email    string   `json:"email"`
		Verified bool     `json:"email_verified"`
		Groups   []string `json:"groups"`
	}
	if err := id.Claims(&c); err != nil {
		return Person{}, errors.New("the sign-in server's answer can't be read")
	}
	p := Person{Name: or(c.User, or(c.Name, or(c.Email, id.Subject))), Is: c.Groups}
	if c.User != "" {
		p.Is = append(p.Is, c.User)
	}
	if c.Email != "" && c.Verified {
		p.Is = append(p.Is, c.Email)
	}
	return p, nil
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
