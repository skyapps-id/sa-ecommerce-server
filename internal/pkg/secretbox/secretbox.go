// Package secretbox encrypts the keys the store keeps in its database
// (RFC 0022 §5). The master secret stays in the environment, so a copy of the
// database alone gives nothing away.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// MinSecret is the shortest master secret taken.
const MinSecret = 32

const version = "v1:"

// ErrOpen: made with another master secret, for another field, or changed.
var ErrOpen = errors.New("secretbox: cannot be decrypted")

type Box struct{ aead cipher.AEAD }

func New(secret string) (*Box, error) {
	if len(secret) < MinSecret {
		return nil, fmt.Errorf("secretbox: the secret needs at least %d characters", MinSecret)
	}
	key, err := hkdf.Key(sha256.New, []byte(secret), nil, "sa-ecommerce settings v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal encrypts plain for one field; it opens only under the same name.
func (b *Box) Seal(field, plain string) string {
	nonce := make([]byte, b.aead.NonceSize())
	_, _ = rand.Read(nonce) // Never fails (crypto/rand).
	return version + base64.RawStdEncoding.EncodeToString(b.aead.Seal(nonce, nonce, []byte(plain), []byte(field)))
}

func (b *Box) Open(field, sealed string) (string, error) {
	text, ok := strings.CutPrefix(sealed, version)
	if !ok {
		return "", ErrOpen
	}
	raw, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil || len(raw) < b.aead.NonceSize() {
		return "", ErrOpen
	}
	n := b.aead.NonceSize()
	plain, err := b.aead.Open(nil, raw[:n], raw[n:], []byte(field))
	if err != nil {
		return "", ErrOpen
	}
	return string(plain), nil
}
