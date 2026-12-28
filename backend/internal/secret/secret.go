// Package secret encrypts values for storage and makes random tokens.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
)

// Box encrypts with AES-256-GCM. The purpose is bound to each value, so a value cannot be
// moved to another place in the database.
type Box struct{ aead cipher.AEAD }

func NewBox(key string) (*Box, error) {
	if len(key) < 32 {
		return nil, errors.New("the key must have at least 32 characters")
	}
	k, err := hkdf.Key(sha256.New, []byte(key), nil, "myvm storage v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead}, nil
}

func (b *Box) Seal(value []byte, purpose string) []byte {
	return b.aead.Seal(nil, nil, value, []byte(purpose))
}

func (b *Box) Open(sealed []byte, purpose string) ([]byte, error) {
	if len(sealed) < b.aead.Overhead() {
		return nil, errors.New("sealed value is too short")
	}
	return b.aead.Open(nil, nil, sealed, []byte(purpose))
}

// NewToken returns 256 random bits as text that is safe in cookies, headers and shells.
func NewToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is what gets stored. A plain hash is enough because tokens are fully random.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
