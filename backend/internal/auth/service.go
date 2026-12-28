// Package auth checks who may log in to MyVM. Logging in only gives the right to look; every
// change on a VM needs a code that the VM itself checks.
package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/totp"
)

const (
	sessionLife = 30 * 24 * time.Hour
	sessionIdle = 7 * 24 * time.Hour
	stepLife    = 5 * time.Minute // time to type the code after the password
	maxSteps    = 1000

	// TOTPPurpose binds the encrypted authenticator secret to its use.
	TOTPPurpose = "admin totp"
)

type Service struct {
	store *store.Store
	box   *secret.Box
	now   func() time.Time
	// hashing limits simultaneous password checks, because each one takes 19 MB.
	hashing chan struct{}
	// decoy is checked when the username is wrong, so both mistakes take equally long.
	decoy string

	mu    sync.Mutex
	steps map[string]time.Time // logins that passed the password, by token hash
}

func New(s *store.Store, box *secret.Box) *Service {
	return &Service{
		store: s, box: box, now: time.Now,
		hashing: make(chan struct{}, 2),
		decoy:   HashPassword(secret.NewToken()),
		steps:   map[string]time.Time{},
	}
}

// Visitor is who is asking.
type Visitor struct {
	IP     netip.Addr
	Label  string // browser and system, for the audit log
	Device string // token of a trusted device, if the browser has one
}

// Refusal explains a failed login.
type Refusal struct {
	Wrong     bool // password or code was wrong
	Expired   bool // the password step is too long ago
	Left      int  // tries left
	Until     time.Time
	Permanent bool
}

func (r *Refusal) Error() string { return "login refused" }

const devicePrefix = "device:"

// source decides whose tries are counted. A trusted device has its own counter, so a
// stranger on the same network cannot lock the admin out.
func (s *Service) source(ctx context.Context, v Visitor) (string, error) {
	if v.Device != "" {
		d, err := s.store.DeviceByToken(ctx, secret.HashToken(v.Device))
		if err == nil {
			return devicePrefix + d.ID, nil
		} else if !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
	}
	return SourceForIP(v.IP), nil
}

// SourceForIP groups IPv6 addresses by /64, the block that one home or server controls.
func SourceForIP(ip netip.Addr) string {
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return "ip:" + p.String()
		}
	}
	return "ip:" + ip.String()
}

// Blocked tells a visitor that has not tried anything yet whether trying is possible.
func (s *Service) Blocked(ctx context.Context, v Visitor) (*Refusal, error) {
	source, err := s.source(ctx, v)
	if err != nil {
		return nil, err
	}
	b, err := s.store.Block(ctx, source)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !blocked(b, s.now()) {
		return nil, nil
	}
	return &Refusal{Until: b.Until, Permanent: b.Permanent}, nil
}

// attempt counts a try, runs check, and takes the try back when check succeeds.
func (s *Service) attempt(ctx context.Context, v Visitor, check func() (bool, error)) (source string, err error) {
	if source, err = s.source(ctx, v); err != nil {
		return "", err
	}
	now, denied, caused := s.now(), false, false
	b, err := s.store.ChangeBlock(ctx, source, func(b store.Block) store.Block {
		denied = blocked(b, now)
		after := try(b, now)
		caused = !denied && blocked(after, now)
		return after
	})
	if err != nil {
		return "", err
	}
	if denied {
		return "", &Refusal{Until: b.Until, Permanent: b.Permanent}
	}
	ok, err := check()
	if err == nil && !ok {
		if err := s.store.Record(ctx, store.AuditEntry{Action: "login-failed", Subject: v.IP.String(), Device: v.Label, IP: v.IP.String()}); err != nil {
			return "", err
		}
		r := &Refusal{Wrong: true, Left: Tries - b.Fails, Until: b.Until, Permanent: b.Permanent}
		if caused {
			r.Left = 0
		}
		return "", r
	}
	if _, undo := s.store.ChangeBlock(ctx, source, func(b store.Block) store.Block { return refund(b, caused) }); undo != nil && err == nil {
		err = undo
	}
	return source, err
}

// Password is the first step. It returns a token for the second one.
func (s *Service) Password(ctx context.Context, v Visitor, username, password string) (string, error) {
	_, err := s.attempt(ctx, v, func() (bool, error) {
		admin, err := s.store.Admin(ctx)
		known := err == nil
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
		hash := admin.PasswordHash
		if !known || subtle.ConstantTimeCompare([]byte(admin.Username), []byte(username)) != 1 {
			known, hash = false, s.decoy
		}
		select {
		case s.hashing <- struct{}{}:
			defer func() { <-s.hashing }()
		case <-ctx.Done():
			return false, ctx.Err()
		}
		return checkPassword(hash, password) && known, nil
	})
	if err != nil {
		return "", err
	}
	token := secret.NewToken()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, until := range s.steps {
		if until.Before(now) || len(s.steps) >= maxSteps {
			delete(s.steps, k)
		}
	}
	s.steps[string(secret.HashToken(token))] = now.Add(stepLife)
	return token, nil
}

const (
	// codeTries is how many wrong codes a day all unknown browsers may try together. Someone who
	// has the password could otherwise guess from many networks, each below its own limit.
	codeTries  = 30
	codeWindow = 24 * time.Hour
	codeSource = "codes"
)

// countCode counts a code before it is checked, unless it comes from a browser that logged in
// before. Call the result when it was not a wrong guess.
func (s *Service) countCode(ctx context.Context, v Visitor) (refund func() error, err error) {
	source, err := s.source(ctx, v)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(source, devicePrefix) {
		return func() error { return nil }, nil
	}
	now, full := s.now(), false
	b, err := s.store.ChangeBlock(ctx, codeSource, func(b store.Block) store.Block {
		if now.Sub(b.LastTry) >= codeWindow {
			b.Fails, b.LastTry = 0, now // LastTry is when the day began
		}
		if full = b.Fails >= codeTries; !full {
			b.Fails++
		}
		return b
	})
	if err != nil {
		return nil, err
	}
	if full {
		return nil, &Refusal{Until: b.LastTry.Add(codeWindow)}
	}
	return func() error {
		_, err := s.store.ChangeBlock(ctx, codeSource, func(b store.Block) store.Block {
			b.Fails = max(b.Fails-1, 0)
			return b
		})
		return err
	}, nil
}

// Session is a finished login. Device replaces the device token of the browser.
type Session struct {
	Token  string
	Device string
	Until  time.Time
}

// Code is the second step.
func (s *Service) Code(ctx context.Context, v Visitor, step, code string) (Session, error) {
	key := string(secret.HashToken(step))
	s.mu.Lock()
	until, ok := s.steps[key]
	s.mu.Unlock()
	if !ok || until.Before(s.now()) {
		return Session{}, &Refusal{Expired: true}
	}
	refund, err := s.countCode(ctx, v)
	if err != nil {
		return Session{}, err
	}
	source, err := s.attempt(ctx, v, func() (bool, error) {
		admin, err := s.store.Admin(ctx)
		if err != nil {
			return false, err
		}
		key, err := s.box.Open(admin.TOTPSecret, TOTPPurpose)
		if err != nil {
			return false, errors.New("the authenticator secret cannot be read: was MYVM_KEY changed?")
		}
		used, ok := totp.Check(key, code, s.now(), admin.TOTPStep)
		if !ok {
			return false, nil
		}
		if err := s.store.UseCode(ctx, used); errors.Is(err, store.ErrNotFound) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		return true, nil
	})
	if r := (*Refusal)(nil); !errors.As(err, &r) || !r.Wrong { // no guess was made
		if err := refund(); err != nil {
			return Session{}, err
		}
	}
	if err != nil {
		return Session{}, err
	}
	s.mu.Lock()
	delete(s.steps, key)
	s.mu.Unlock()

	out := Session{Token: secret.NewToken(), Device: v.Device, Until: s.now().Add(sessionLife)}
	if _, err := s.store.DeviceByToken(ctx, secret.HashToken(v.Device)); v.Device == "" || err != nil {
		out.Device = secret.NewToken()
	}
	if err := s.store.OpenSession(ctx, secret.HashToken(out.Token), secret.HashToken(out.Device), v.Label, out.Until); err != nil {
		return Session{}, err
	}
	if err := s.store.ClearBlock(ctx, source); err != nil && !errors.Is(err, store.ErrNotFound) {
		return Session{}, err
	}
	return out, s.store.Record(ctx, store.AuditEntry{Action: "login", Device: v.Label, IP: v.IP.String(), OK: true})
}

// Check returns the device behind a session token, or store.ErrNotFound.
func (s *Service) Check(ctx context.Context, token string) (store.Device, error) {
	if token == "" {
		return store.Device{}, store.ErrNotFound
	}
	now := s.now()
	return s.store.Session(ctx, secret.HashToken(token), now, now.Add(-sessionIdle))
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.CloseSession(ctx, secret.HashToken(token))
}

// Tidy removes expired sessions and old counters. Call it now and then.
func (s *Service) Tidy(ctx context.Context) error {
	now := s.now()
	return errors.Join(
		s.store.DropOldSessions(ctx, now, now.Add(-sessionIdle)),
		s.store.DropOldBlocks(ctx, now.Add(-forgetLevels)),
	)
}
