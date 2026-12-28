package main

import (
	"bytes"
	"encoding/base32"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"myvm/internal/agent"
	"myvm/internal/totp"
)

// owner reads the key from the terminal like an authenticator app and types what say returns.
type owner struct {
	out  *bytes.Buffer
	say  func(key []byte) string
	left io.Reader
}

func (o *owner) Read(b []byte) (int, error) {
	if o.left == nil {
		text := regexp.MustCompile(`into the app: ([A-Z2-7]+)`).FindStringSubmatch(o.out.String())[1]
		key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(text)
		o.left = strings.NewReader(o.say(key))
	}
	return o.left.Read(b)
}

func TestNewQRReplacesTheKeyOnlyWhenConfirmed(t *testing.T) {
	t.Setenv("MYVM_MODE", "control")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, agent.NameFile), []byte("vm-2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(say func([]byte) string) (string, error) {
		var out bytes.Buffer
		err := newQR(dir, &owner{out: &out, say: say}, &out)
		return out.String(), err
	}
	read := func() string { b, _ := os.ReadFile(filepath.Join(dir, "key")); return string(b) }

	if _, err := run(func([]byte) string { return "" }); err == nil || read() != "" {
		t.Error("nobody answered, but a key was kept")
	}
	good := func(key []byte) string { return totp.Code(key, totp.StepAt(time.Now())) + "\n" }
	out, err := run(func(key []byte) string { return "12\n" + good(key) })
	if err != nil || !strings.Contains(out, "not right") || !strings.Contains(out, `"MyVM: vm-2"`) || strings.Contains(out, "already has a code") {
		t.Errorf("%v\n%s", err, out)
	}
	first := read()
	if first == "" {
		t.Fatal("no key was kept")
	}
	if out, err := run(func([]byte) string { return "12\n" }); err == nil || read() != first || !strings.Contains(out, "already has a code") {
		t.Errorf("an unconfirmed key replaced the old one: %v", err)
	}
	if _, err := run(good); err != nil || read() == first {
		t.Errorf("the key was not replaced: %v", err)
	}
}

func TestNewQRPrintsNoStrangeName(t *testing.T) {
	t.Setenv("MYVM_MODE", "control")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, agent.NameFile), []byte("a\x1b]0;title\a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := agent.WriteKey(dir, totp.NewSecret(), 0); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_ = newQR(dir, strings.NewReader(""), &out)
	if !strings.Contains(out.String(), "already has a code") || strings.Contains(out.String(), "\x1b]") {
		t.Errorf("the name was printed as it is: %q", out.String()[:min(200, out.Len())])
	}
}

func TestNewQRNeedsAModeWithACode(t *testing.T) {
	t.Setenv("MYVM_MODE", "")
	if err := newQR(t.TempDir(), strings.NewReader(""), io.Discard); err == nil || !strings.Contains(err.Error(), "MYVM_MODE") {
		t.Error(err)
	}
}
