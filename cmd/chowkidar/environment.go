package main

import (
	"context"
	"fmt"
	"strings"

	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
)

// obey puts in place what the environment says about reaching and entering Chowkidar, on
// every start: an install that is kept as code has no one to type it on the page. What the
// environment doesn't name stays as it was set there.
func obey(ctx context.Context, keep *settings.Keeper, getenv func(string) string) error {
	address, issuer := getenv("WEB_ADDRESS"), getenv("SSO_ISSUER")
	if address == "" && issuer == "" {
		return nil
	}
	err := keep.Change(ctx, func(s *settings.Settings) error {
		if address != "" {
			s.Server.WebAddress = strings.TrimRight(address, "/")
		}
		if issuer == "" {
			return nil
		}
		return obeySSO(&s.SignIn, issuer, getenv)
	})
	if err != nil {
		return fmt.Errorf("WEB_ADDRESS and the SSO_ variables can't be used as they are: %w", err)
	}
	return nil
}

func obeySSO(in *settings.SignIn, issuer string, getenv func(string) string) error {
	sso := &in.SSO
	sso.On, sso.Issuer, sso.ClientID, sso.Secret = true, issuer, getenv("SSO_CLIENT_ID"), secret.Text(getenv("SSO_CLIENT_SECRET"))
	for name, to := range map[string]*string{"SSO_NAME": &sso.Name, "SSO_GROUPS_CLAIM": &sso.Claim} {
		if v := getenv(name); v != "" {
			*to = v
		}
	}
	if v := list(getenv("SSO_SCOPES")); v != nil {
		sso.Scopes = v
	}
	for name, role := range map[string]string{"SSO_ADMINS": settings.MayAll, "SSO_OPERATORS": settings.MayAct, "SSO_READERS": settings.MayLook} {
		if theirs := list(getenv(name)); theirs != nil {
			if sso.Roles == nil {
				sso.Roles = map[string][]string{}
			}
			sso.Roles[role] = theirs
		}
	}
	return newcomers(in, getenv("SSO_NEWCOMERS"))
}

// roleNames are the roles as the page calls them, for SSO_NEWCOMERS.
var roleNames = map[string]string{"admin": settings.MayAll, "operator": settings.MayAct, "read only": settings.MayLook, "nobody": ""}

// newcomers says which role new people get, by its name.
func newcomers(in *settings.SignIn, name string) error {
	if name == "" {
		return nil
	}
	role, ok := roleNames[strings.ToLower(name)]
	if !ok {
		return fmt.Errorf("SSO_NEWCOMERS must be Admin, Operator, Read only or nobody, not %q", name)
	}
	in.SSO.Newcomer = role
	return nil
}

// list splits names on commas and leaves out empty ones.
func list(text string) (out []string) {
	for part := range strings.SplitSeq(text, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
