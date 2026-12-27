package main

import (
	"context"
	"fmt"
	"strings"

	"chowkidar/internal/secret"
	"chowkidar/internal/settings"
)

// obey puts in place what the environment says about reaching and entering Chowkidar, on
// every start: an install that is kept as code has no one to type it on the page.
func obey(ctx context.Context, keep *settings.Keeper, getenv func(string) string) error {
	address, issuer := getenv("WEB_ADDRESS"), getenv("SSO_ISSUER")
	if address == "" && issuer == "" {
		return nil
	}
	err := keep.Change(ctx, func(s *settings.Settings) error {
		if address != "" {
			s.Server.WebAddress = strings.TrimRight(address, "/")
		}
		if issuer != "" {
			people := list(getenv("SSO_PEOPLE"))
			s.SignIn.SSO = settings.SSO{
				On: true, Name: getenv("SSO_NAME"), Issuer: issuer, ClientID: getenv("SSO_CLIENT_ID"),
				Secret: secret.Text(getenv("SSO_CLIENT_SECRET")), People: people, Everyone: len(people) == 0,
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("WEB_ADDRESS and the SSO_ variables can't be used as they are: %w", err)
	}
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
