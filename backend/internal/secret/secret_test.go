package secret

import (
	"bytes"
	"strings"
	"testing"
)

func TestBoxOpensOnlyWhatItSealed(t *testing.T) {
	a, _ := NewBox(strings.Repeat("a", 40))
	b, _ := NewBox(strings.Repeat("b", 40))
	sealed := a.Seal([]byte("token"), "telegram")
	if bytes.Contains(sealed, []byte("token")) {
		t.Fatal("the value is readable")
	}
	if got, err := a.Open(sealed, "telegram"); err != nil || string(got) != "token" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := b.Open(sealed, "telegram"); err == nil {
		t.Error("another key opened it")
	}
	if _, err := a.Open(sealed, "totp"); err == nil {
		t.Error("it opened for another purpose")
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := a.Open(sealed, "telegram"); err == nil {
		t.Error("a changed value opened")
	}
	if _, err := a.Open([]byte("x"), "telegram"); err == nil {
		t.Error("a short value opened")
	}
}

func TestShortKeysAreRefused(t *testing.T) {
	if _, err := NewBox("short"); err == nil {
		t.Error("a short key was accepted")
	}
}

func TestTokensAreLongAndDifferent(t *testing.T) {
	a, b := NewToken(), NewToken()
	if a == b || len(a) < 43 || bytes.Equal(HashToken(a), HashToken(b)) {
		t.Errorf("%q %q", a, b)
	}
}
