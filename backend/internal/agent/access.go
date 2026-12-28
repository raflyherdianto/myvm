package agent

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"myvm/internal/secret"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

const (
	keyFile  = "key"      // the secret of the authenticator app
	usedFile = "key-used" // which codes were used, and how often a wrong one was tried

	grantLife = 30 * time.Minute
	offerLife = 10 * time.Minute // as long as the token of the enrolment
	maxTries  = 5
	keySize   = 20
)

// Access decides who may do more than watch. Everything it needs is on this VM: the hub
// passes codes and grants on, and cannot make them. Someone who controls the hub can
// therefore act only while an admin has this VM open, and only as far as the ceiling allows.
type Access struct {
	dir     string
	ceiling string
	log     *slog.Logger
	now     func() time.Time

	mu     sync.Mutex
	grants map[[32]byte]grant // by the hash of the grant
	offer  *offer
}

type grant struct {
	mode  string
	key   string // access ends when the key is replaced
	until time.Time
}

// offer lets the page that added this VM show the QR code.
type offer struct {
	token string
	until time.Time
	key   []byte // shown, but not confirmed yet
}

type vmKey struct {
	Secret string `json:"secret"`
	Used   int64  `json:"used"` // the code that confirmed the key

	secret []byte
	id     string
}

type usage struct {
	Key    string    `json:"key"` // the rest is about this key only
	Used   int64     `json:"used"`
	Fails  int       `json:"fails"`
	Blocks int       `json:"blocks"`
	Until  time.Time `json:"until"`
}

// Denied says why something is not allowed. The page explains it.
type Denied struct {
	Why  string // see wire.Answer
	Left int
	For  time.Duration
}

func (d *Denied) Error() string { return "denied: " + d.Why }

func NewAccess(dir, ceiling string, log *slog.Logger) *Access {
	return &Access{dir: dir, ceiling: ceiling, log: log, now: time.Now, grants: map[[32]byte]grant{}}
}

// WriteKey replaces the key. All open access ends, because it belongs to the old key. The
// notes about the old key go too, which also repairs them when they are damaged.
func WriteKey(dir string, key []byte, used int64) error {
	b, err := json.Marshal(vmKey{Secret: totp.Text(key), Used: used})
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, keyFile), string(b)); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, usedFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// key reads the file every time, because "agent new-qr" replaces it from another process.
func (a *Access) key() (*vmKey, error) {
	b, err := os.ReadFile(filepath.Join(a.dir, keyFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, &Denied{Why: "no-key"}
	} else if err != nil {
		return nil, err
	}
	var k vmKey
	if err := json.Unmarshal(b, &k); err != nil {
		return nil, fmt.Errorf("the file %s is damaged: %w", keyFile, err)
	}
	k.secret, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(k.Secret)
	if err != nil || len(k.secret) != keySize {
		return nil, fmt.Errorf("the file %s is damaged", keyFile)
	}
	sum := sha256.Sum256(k.secret)
	k.id = hex.EncodeToString(sum[:8])
	return &k, nil
}

func (a *Access) HasKey() bool {
	_, err := os.Stat(filepath.Join(a.dir, keyFile))
	return !errors.Is(err, os.ErrNotExist) // a key that cannot be read must not be replaced from the page
}

func (a *Access) usage(k *vmKey) (usage, error) {
	fresh := usage{Key: k.id, Used: k.Used}
	b, err := os.ReadFile(filepath.Join(a.dir, usedFile))
	if errors.Is(err, os.ErrNotExist) {
		return fresh, nil
	} else if err != nil {
		return fresh, err
	}
	var u usage
	if err := json.Unmarshal(b, &u); err != nil {
		return fresh, fmt.Errorf("the file %s is damaged: %w", usedFile, err)
	}
	if u.Key != k.id {
		return fresh, nil
	}
	return u, nil
}

func (a *Access) keep(u usage) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(a.dir, usedFile), string(b))
}

// blockFor doubles with every block, so that guessing gets nowhere, up to one day.
func blockFor(blocks int) time.Duration {
	d := 15 * time.Minute
	for i := 1; i < blocks && d < 24*time.Hour; i++ {
		d *= 2
	}
	return min(d, 24*time.Hour)
}

// Unlock trades a code for access of 30 minutes. It replaces the access named by old.
func (a *Access) Unlock(mode, code, old string) (string, time.Duration, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if wire.Rank(mode) < wire.Rank("control") || wire.Rank(mode) > wire.Rank(a.ceiling) {
		return "", 0, &Denied{Why: "mode"}
	}
	k, err := a.key()
	if err != nil {
		return "", 0, err
	}
	u, err := a.usage(k)
	if err != nil {
		return "", 0, err
	}
	now := a.now()
	if left := u.Until.Sub(now.Round(0)); left > 0 {
		return "", 0, &Denied{Why: "blocked", For: min(left, 24*time.Hour)}
	}
	step, ok := totp.Check(k.secret, code, now, u.Used)
	if !ok {
		denied := &Denied{Why: "wrong"}
		if u.Fails++; u.Fails >= maxTries {
			u.Fails, u.Blocks = 0, u.Blocks+1
			denied.Why, denied.For = "blocked", blockFor(u.Blocks)
			u.Until = now.Round(0).Add(denied.For)
		} else {
			denied.Left = maxTries - u.Fails
		}
		if err := a.keep(u); err != nil {
			return "", 0, err
		}
		a.log.Warn("a wrong code was tried", "left", denied.Left)
		return "", 0, denied
	}
	// Kept before access opens: a code that could not be noted down would work twice.
	if err := a.keep(usage{Key: k.id, Used: step}); err != nil {
		return "", 0, err
	}
	for h, g := range a.grants {
		if g.over(now) || g.key != k.id {
			delete(a.grants, h)
		}
	}
	delete(a.grants, sha256.Sum256([]byte(old)))
	token := secret.NewToken()
	a.grants[sha256.Sum256([]byte(token))] = grant{mode: mode, key: k.id, until: now.Add(grantLife)}
	a.log.Info("access opened", "mode", mode)
	return token, grantLife, nil
}

// over compares both clocks. The one that counts steadily may stand still while a VM sleeps,
// and the one on the wall can be turned back.
func (g grant) over(now time.Time) bool {
	return !now.Before(g.until) || !now.Round(0).Before(g.until.Round(0))
}

// Check tells whether a grant allows something right now.
func (a *Access) Check(token, mode string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if wire.Rank(mode) > wire.Rank(a.ceiling) {
		return &Denied{Why: "mode"}
	}
	hash := sha256.Sum256([]byte(token))
	g, ok := a.grants[hash]
	if !ok {
		return &Denied{Why: "locked"}
	}
	k, err := a.key()
	if err != nil || g.key != k.id || g.over(a.now()) {
		delete(a.grants, hash)
		return &Denied{Why: "locked"}
	}
	if wire.Rank(g.mode) < wire.Rank(mode) {
		return &Denied{Why: "locked"}
	}
	return nil
}

func (a *Access) Lock(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.grants, sha256.Sum256([]byte(token)))
}

// Offer allows the page that made the enrolment token to show a key, once. It is called when
// this VM enrols for the first time. Later keys can only be made on the VM itself.
func (a *Access) Offer(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if token != "" && !a.HasKey() && wire.Rank(a.ceiling) >= wire.Rank("control") {
		a.offer = &offer{token: token, until: a.now().Add(offerLife)}
	}
}

func (a *Access) offered(token string) (*offer, error) {
	o := a.offer
	if o == nil || a.HasKey() || !a.now().Before(o.until) || subtle.ConstantTimeCompare([]byte(o.token), []byte(token)) != 1 {
		return nil, &Denied{Why: "no-offer"}
	}
	return o, nil
}

// NewKey makes a key for the authenticator app. It has no effect until it is confirmed.
func (a *Access) NewKey(token string) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	o, err := a.offered(token)
	if err != nil {
		return nil, err
	}
	o.key = totp.NewSecret()
	return bytes.Clone(o.key), nil
}

func (a *Access) ConfirmKey(token, code string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	o, err := a.offered(token)
	if err != nil {
		return err
	}
	if o.key == nil {
		return &Denied{Why: "no-offer"}
	}
	step, ok := totp.Check(o.key, code, a.now(), 0)
	if !ok {
		return &Denied{Why: "wrong"}
	}
	if err := WriteKey(a.dir, o.key, step); err != nil {
		return err
	}
	a.offer = nil
	a.log.Info("this VM has a code of its own now")
	return nil
}
