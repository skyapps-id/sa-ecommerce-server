package token

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// Sign makes a link token out of a row's id: only who holds secret can make
// one, so the row does not have to keep it. purpose keeps kinds apart.
func Sign(secret []byte, purpose, id string) string {
	return id + "." + mac(secret, purpose, id)
}

// Open returns the id of a token Sign made for the same purpose.
func Open(secret []byte, purpose, raw string) (id string, ok bool) {
	id, sum, found := strings.Cut(raw, ".")
	if !found || !hmac.Equal([]byte(sum), []byte(mac(secret, purpose, id))) {
		return "", false
	}
	return id, true
}

func mac(secret []byte, purpose, id string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(purpose + ":" + id))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
