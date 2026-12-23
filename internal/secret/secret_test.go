package secret

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestASecretNeverShows(t *testing.T) {
	v := struct{ Token Text }{"hunter2"}
	raw, _ := json.Marshal(v)
	for _, out := range []string{string(raw), fmt.Sprintf("%v %+v %#v %s", v, v, v, v.Token)} {
		if strings.Contains(out, "hunter2") || !strings.Contains(out, Mask) {
			t.Error(out)
		}
	}
	if Text(Mask).Or("old") != "old" || Text("new").Or("old") != "new" || Text("").Or("old") != "" {
		t.Error("a form that sends the mask back must keep the old value, and nothing else must")
	}
}

func TestBoxReadsWhatTheOldVersionSealed(t *testing.T) {
	const old = "enc:v1:W2p0H3S7TkDFO6c4d8/ITvlu003RMpIm9tepG+SGWzh3PSA=" // made by version 0.5.23
	b, _ := NewBox("a passphrase")
	for _, sealed := range []string{old, b.Seal("hunter2"), "hunter2"} {
		if got, err := b.Open(sealed); err != nil || got != "hunter2" {
			t.Errorf("%q: %q %v", sealed, got, err)
		}
	}
	other, _ := NewBox("another")
	if _, err := other.Open(old); err == nil {
		t.Error("the wrong key must be reported")
	}
	if _, err := b.Open(prefix + "AAAA"); err == nil {
		t.Error("damage must be reported")
	}
}

func TestPassphraseIsMadeOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "data", "secret.key")
	first, err := Passphrase("", file)
	again, _ := Passphrase("", file)
	given, _ := Passphrase("mine", file)
	if err != nil || first == "" || first != again || given != "mine" {
		t.Errorf("%q %q %q %v", first, again, given, err)
	}
}
