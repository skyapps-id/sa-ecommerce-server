package password

import "testing"

func TestHashVerify(t *testing.T) {
	h, err := Hash("Password25!")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify("Password25!", h); err != nil {
		t.Fatalf("verify correct password: %v", err)
	}
	if err := Verify("wrong", h); err == nil {
		t.Fatal("verify wrong password: expected error")
	}
}
