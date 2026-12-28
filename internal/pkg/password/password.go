package password

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

// bcryptCost balances login latency against brute-force resistance.
// 10 is the OWASP-recommended minimum.
const bcryptCost = 10

// maxBcryptInput is bcrypt's hard input limit; longer passwords are
// rejected instead of being silently truncated.
const maxBcryptInput = 72

// Hash returns a bcrypt hash in the form $2a$10$<salt+hash>.
func Hash(plain string) (string, error) {
	if len(plain) == 0 {
		return "", errors.New("empty password")
	}
	if len(plain) > maxBcryptInput {
		return "", errors.New("password too long")
	}

	h, err := bcrypt.GenerateFromPassword([]byte(plain), bcryptCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// Verify checks a plaintext password against a bcrypt-encoded hash.
func Verify(plain, encoded string) error {
	if len(plain) > maxBcryptInput {
		return errors.New("password too long")
	}
	return bcrypt.CompareHashAndPassword([]byte(encoded), []byte(plain))
}
