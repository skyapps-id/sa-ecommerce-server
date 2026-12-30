package disposable

import "testing"

func TestEmail(t *testing.T) {
	for email, want := range map[string]bool{
		"a@yopmail.com":              true,
		"a@mailinator.com":           true,
		"a@inbox.mailinator.com":     true,
		"a@temp-mail.org":            true,
		"a@guerrillamail.com":        true,
		"a@10minutemail.com":         true,
		"yopmail.com@gmail.com":      false,
		"a@notyopmail.com":           false,
		"a@gmail.com":                false,
		"a@yahoo.co.id":              false,
		"a@outlook.com":              false,
		"a@icloud.com":               false,
		"a@privaterelay.appleid.com": false,
		"a@toko.co.id":               false,
		"siti@mail.test":             false,
	} {
		if got := Email(email); got != want {
			t.Errorf("Email(%q) = %v, want %v", email, got, want)
		}
	}
}
