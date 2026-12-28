package totp

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// Codes from RFC 6238, appendix B, cut to six digits.
func TestCodesMatchTheStandard(t *testing.T) {
	secret := []byte("12345678901234567890")
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := Code(secret, StepAt(time.Unix(unix, 0))); got != want {
			t.Errorf("code at %d = %s, want %s", unix, got, want)
		}
	}
}

func TestCheckAcceptsNeighbouringStepsOnce(t *testing.T) {
	secret, now := NewSecret(), time.Unix(1_800_000_000, 0)
	step := StepAt(now)
	for _, d := range []int64{-1, 0, 1} {
		if got, ok := Check(secret, Code(secret, step+d), now, 0); !ok || got != step+d {
			t.Errorf("offset %d: %d %v", d, got, ok)
		}
	}
	for _, d := range []int64{-2, 2} {
		if _, ok := Check(secret, Code(secret, step+d), now, 0); ok {
			t.Errorf("offset %d was accepted", d)
		}
	}
	if _, ok := Check(secret, Code(secret, step), now, step); ok {
		t.Error("a used code was accepted again")
	}
	if _, ok := Check(secret, Code(secret, step-1), now, step); ok {
		t.Error("a code older than the last used one was accepted")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef", "12 456"} {
		if _, ok := Check(secret, bad, now, 0); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestURIIsReadByAuthenticatorApps(t *testing.T) {
	secret := []byte("12345678901234567890")
	u, err := url.Parse(URI(secret, "vm-1"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/MyVM:vm-1" || u.Query().Get("issuer") != "MyVM" ||
		u.Query().Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || strings.Contains(u.String(), "+") {
		t.Fatalf("uri = %s", u)
	}
}
