package auth

import (
	"errors"
	"testing"
)

func TestTokensAndUserCodes(t *testing.T) {
	raw, hash, err := NewToken(32)
	if err != nil {
		t.Fatal(err)
	}
	if raw == "" || hash != HashToken(raw) || raw == hash {
		t.Fatal("token and hash invariant failed")
	}
	code, err := NewUserCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("unexpected user code %q", code)
	}
	if got := NormalizeUserCode(" abcd2345 "); got != "ABCD-2345" {
		t.Fatalf("normalized code = %q", got)
	}
	if got := NormalizeUserCode("short"); got != "SHORT" {
		t.Fatalf("short normalized code = %q", got)
	}
}

func TestTokenRandomFailures(t *testing.T) {
	original := tokenRandomRead
	tokenRandomRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }
	t.Cleanup(func() { tokenRandomRead = original })
	if _, _, err := NewToken(32); err == nil {
		t.Fatal("expected token generation failure")
	}
	if _, err := NewUserCode(); err == nil {
		t.Fatal("expected user code generation failure")
	}
}
