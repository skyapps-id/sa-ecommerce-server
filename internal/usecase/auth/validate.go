package auth

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"sa-ecommerce/server/internal/pkg/contact"
	"sa-ecommerce/server/internal/pkg/password"
)

const (
	MinPasswordLen = 8
	// MaxPasswordLen is bcrypt's input limit, in bytes.
	MaxPasswordLen = 72
	MaxNameLen     = 100
)

// CheckPassword is shared with the account usecase.
func CheckPassword(field, pw string) error {
	if utf8.RuneCountInString(pw) < MinPasswordLen || len(pw) > MaxPasswordLen {
		return invalid(field, fmt.Sprintf("%d to %d characters", MinPasswordLen, MaxPasswordLen))
	}
	return nil
}

// CleanName trims and checks a person's name.
func CleanName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > MaxNameLen {
		return n, invalid("name", fmt.Sprintf("required, at most %d characters", MaxNameLen))
	}
	return n, nil
}

// CleanPhone normalizes an optional phone; empty means none.
func CleanPhone(field string, phone *string) (*string, error) {
	if phone == nil || strings.TrimSpace(*phone) == "" {
		return nil, nil
	}
	p, ok := contact.NormalizePhone(*phone)
	if !ok {
		return nil, invalid(field, "8 to 15 digits, may start with +")
	}
	return &p, nil
}

// dummyHash lets a login for an unknown email cost one bcrypt comparison too,
// so response time does not reveal which emails exist (RFC 0006 S6).
var dummyHash = sync.OnceValue(func() string {
	h, err := password.Hash("not-a-real-password")
	if err != nil {
		panic(err)
	}
	return h
})
