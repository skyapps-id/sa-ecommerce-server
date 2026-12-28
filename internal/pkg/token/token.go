// Package token makes opaque session tokens. Only Hash(token) is stored, so a
// leaked table does not leak sessions.
package token

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// size is 32 random bytes: 256 bits, far beyond guessing.
const size = 32

// New returns a URL-safe token and its hash.
func New() (raw, hash string, err error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, Hash(raw), nil
}

// Hash is the hex SHA-256 of a token. A fast hash is enough: tokens are random.
func Hash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
