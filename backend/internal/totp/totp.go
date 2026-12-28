// Package totp makes and checks the six-digit codes of authenticator apps (RFC 6238).
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

const period = 30

func NewSecret() []byte {
	b := make([]byte, 20)
	rand.Read(b)
	return b
}

func StepAt(t time.Time) int64 { return t.Unix() / period }

func Code(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	at := sum[len(sum)-1] & 0xf
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[at:])&0x7fffffff)%1_000_000)
}

// Check accepts the current code and its neighbours, because clocks differ a little. It
// returns the step of the code. The caller must store it and pass it as used next time, so
// that no code works twice.
func Check(secret []byte, code string, now time.Time, used int64) (int64, bool) {
	var found int64
	for d := int64(-1); d <= 1; d++ {
		step := StepAt(now) + d
		if subtle.ConstantTimeCompare([]byte(Code(secret, step)), []byte(code)) == 1 && step > used {
			found = step
		}
	}
	return found, found != 0
}

func Text(secret []byte) string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
}

// URI is the content of the QR code. The app shows the entry as "MyVM: name".
func URI(secret []byte, name string) string { return TextURI(Text(secret), name) }

// TextURI is URI for a secret that is already text.
func TextURI(secret, name string) string {
	return "otpauth://totp/MyVM:" + url.PathEscape(name) + "?secret=" + secret + "&issuer=MyVM"
}
