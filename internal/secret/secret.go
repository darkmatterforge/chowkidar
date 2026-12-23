// Package secret keeps passwords and tokens out of logs, web answers and plain files.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Mask is what anyone sees in place of a secret.
const Mask = "••••••••"

// Text is a secret. Printing it, logging it or sending it as JSON gives the mask;
// only the sealed settings file holds the real value.
type Text string

// String hides the value.
func (t Text) String() string {
	if t == "" {
		return ""
	}
	return Mask
}

// GoString hides the value from %#v.
func (t Text) GoString() string { return t.String() }

// MarshalJSON hides the value.
func (t Text) MarshalJSON() ([]byte, error) { return json.Marshal(t.String()) }

// Reveal returns the real value, for the one place that needs it.
func (t Text) Reveal() string { return string(t) }

// Or keeps the old value when the mask came back unchanged from a form.
func (t Text) Or(old Text) Text {
	if t == Mask {
		return old
	}
	return t
}

const prefix = "enc:v1:" // the same format as before version 1.0

// Box seals text with a key.
type Box struct{ gcm cipher.AEAD }

// NewBox makes the key from a passphrase, the same way as before version 1.0.
func NewBox(passphrase string) (*Box, error) {
	key, err := pbkdf2.Key(sha256.New, passphrase, []byte("chowkidar-enc-v1"), 100_000, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	return &Box{gcm}, err
}

// Passphrase returns the given one, or else the one in the file, made on first use.
func Passphrase(given, file string) (string, error) {
	if given != "" {
		return given, nil
	}
	raw, err := os.ReadFile(file) // #nosec G304 -- a fixed name in the config folder
	if err == nil {
		return strings.TrimSpace(string(raw)), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	made := rand.Text()
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return "", err
	}
	return made, os.WriteFile(file, []byte(made+"\n"), 0o600)
}

// Seal encrypts text.
func (b *Box) Seal(plain string) string {
	nonce := make([]byte, b.gcm.NonceSize())
	_, _ = rand.Read(nonce) // never fails
	return prefix + base64.StdEncoding.EncodeToString(b.gcm.Seal(nonce, nonce, []byte(plain), nil))
}

// Open decrypts what Seal made. Text that was never sealed comes back as it is.
func (b *Box) Open(sealed string) (string, error) {
	coded, ok := strings.CutPrefix(sealed, prefix)
	if !ok {
		return sealed, nil
	}
	raw, err := base64.StdEncoding.DecodeString(coded)
	if err != nil || len(raw) < b.gcm.NonceSize() {
		return "", errors.New("the sealed value is damaged")
	}
	plain, err := b.gcm.Open(nil, raw[:b.gcm.NonceSize()], raw[b.gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("the key doesn't fit, has CHOWKIDAR_SECRET_KEY changed? %w", err)
	}
	return string(plain), nil
}

// New makes a secret nobody can guess.
func New() Text { return Text(rand.Text()) }
