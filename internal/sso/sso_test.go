package sso

import (
	"slices"
	"testing"
)

func TestGroupsAreFoundWhereverTheServerPutsThem(t *testing.T) {
	claims := map[string]any{
		"groups": []any{"a", "b", 3}, "role": "one", "https://example.com/roles": []any{"c"},
		"realm_access": map[string]any{"roles": []any{"d"}},
	}
	for claim, want := range map[string][]string{"groups": {"a", "b"}, "role": {"one"}, "https://example.com/roles": {"c"}, "realm_access.roles": {"d"}} {
		if got, ok := groupsIn(claims, claim); !ok || !slices.Equal(got, want) {
			t.Errorf("%s: %v %v", claim, got, ok)
		}
	}
	for _, claim := range []string{"none", "realm_access.none", "role.more"} {
		if got, ok := groupsIn(claims, claim); ok || got != nil {
			t.Errorf("%s: %v", claim, got)
		}
	}
}
