package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "correct horse battery staple") {
		t.Fatal("expected password to match")
	}
	if CheckPassword(hash, "wrong password") {
		t.Fatal("wrong password matched")
	}
}

func TestPasswordValidationAndMalformedHashes(t *testing.T) {
	if err := ValidatePassword("too short"); err == nil {
		t.Fatal("expected a minimum-length error")
	}
	if _, err := HashPassword("too short"); err == nil {
		t.Fatal("expected hashing to validate the password")
	}
	if err := ValidatePassword(strings.Repeat("x", 1025)); err == nil {
		t.Fatal("expected a maximum-length error")
	}
	for _, value := range []string{
		"",
		"$argon2i$v=19$m=1,t=1,p=1$bad$bad",
		"$argon2id$v=19$invalid$YWJjZGVmZ2g$YWJjZGVmZ2hpamtsbW5vcA",
		"$argon2id$v=19$m=999999,t=1,p=1$YWJjZGVmZ2g$YWJjZGVmZ2hpamtsbW5vcA",
		"$argon2id$v=19$m=1,t=1,p=1$!$YWJjZGVmZ2hpamtsbW5vcA",
		"$argon2id$v=19$m=1,t=1,p=1$YWJj$YWJjZGVmZ2hpamtsbW5vcA",
		"$argon2id$v=19$m=1,t=1,p=1$YWJjZGVmZ2g$!",
		"$argon2id$v=19$m=1,t=1,p=1$YWJjZGVmZ2g$YWJj",
	} {
		if CheckPassword(value, "anything") {
			t.Fatalf("malformed hash %q matched", value)
		}
	}
}

func TestHashPasswordRandomFailure(t *testing.T) {
	original := passwordRandomRead
	passwordRandomRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { passwordRandomRead = original })
	if _, err := HashPassword("correct horse battery staple"); err == nil {
		t.Fatal("expected salt generation failure")
	}
}
