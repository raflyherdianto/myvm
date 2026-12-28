//go:build db

package auth

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/store/storetest"
	"myvm/internal/totp"
)

var ctx = context.Background()

const pass = "four unrelated words here"

type world struct {
	*Service
	t   *testing.T
	key []byte
	at  time.Time
}

func newWorld(t *testing.T) *world {
	s, _ := storetest.New(t)
	box, err := secret.NewBox(strings.Repeat("k", 40))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{Service: New(s, box), t: t, key: totp.NewSecret(), at: time.Now()}
	w.now = func() time.Time { return w.at }
	if err := s.CreateAdmin(ctx, store.Admin{Username: "admin", PasswordHash: HashPassword(pass), TOTPSecret: box.Seal(w.key, TOTPPurpose)}); err != nil {
		t.Fatal(err)
	}
	return w
}

// nextCode moves time to a fresh code.
func (w *world) nextCode() string {
	w.at = w.at.Add(31 * time.Second)
	return totp.Code(w.key, totp.StepAt(w.at))
}

func (w *world) login(v Visitor) (Session, error) {
	step, err := w.Password(ctx, v, "admin", pass)
	if err != nil {
		return Session{}, err
	}
	return w.Code(ctx, v, step, w.nextCode())
}

func from(ip string) Visitor { return Visitor{IP: netip.MustParseAddr(ip), Label: "Chrome, Windows"} }

func refused(t *testing.T, err error) *Refusal {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not refused: %v", err)
	}
	return r
}

func TestLoginGivesASessionThatEnds(t *testing.T) {
	w := newWorld(t)
	s, err := w.login(from("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}
	if d, err := w.Check(ctx, s.Token); err != nil || d.Label != "Chrome, Windows" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := w.Check(ctx, s.Device); err == nil {
		t.Error("a device token works as a session")
	}
	for range 5 { // used every six days: stays valid until the hard limit
		w.at = w.at.Add(6 * 24 * time.Hour)
		if _, err := w.Check(ctx, s.Token); err != nil && w.at.Before(s.Until) {
			t.Fatalf("ended early: %v", err)
		}
	}
	w.at = s.Until.Add(time.Second)
	if _, err := w.Check(ctx, s.Token); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("still valid after 30 days: %v", err)
	}

	idle, err := w.login(from("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}
	w.at = w.at.Add(8 * 24 * time.Hour)
	if _, err := w.Check(ctx, idle.Token); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("still valid after 8 unused days: %v", err)
	}
}

func TestLogoutEndsTheSession(t *testing.T) {
	w := newWorld(t)
	s, err := w.login(from("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Logout(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Check(ctx, s.Token); !errors.Is(err, store.ErrNotFound) {
		t.Error("the session still works")
	}
}

func TestWrongNameAndWrongPasswordLookTheSame(t *testing.T) {
	w := newWorld(t)
	_, a := w.Password(ctx, from("203.0.113.1"), "admin", "not the password")
	_, b := w.Password(ctx, from("203.0.113.2"), "nobody", pass)
	if *refused(t, a) != *refused(t, b) {
		t.Errorf("%+v and %+v", a, b)
	}
}

func TestACodeWorksOnce(t *testing.T) {
	w := newWorld(t)
	v := from("203.0.113.1")
	one, _ := w.Password(ctx, v, "admin", pass)
	two, _ := w.Password(ctx, v, "admin", pass)
	code := w.nextCode()
	if _, err := w.Code(ctx, v, one, code); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Code(ctx, v, two, code); !refused(t, err).Wrong {
		t.Error("the same code opened a second session")
	}
	if _, err := w.Code(ctx, v, one, w.nextCode()); !refused(t, err).Expired {
		t.Error("a finished login was used again")
	}
}

func TestTheCodeStepNeedsTheRightPassword(t *testing.T) {
	w := newWorld(t)
	for _, step := range []string{"", "made-up"} {
		if _, err := w.Code(ctx, from("203.0.113.1"), step, w.nextCode()); !refused(t, err).Expired {
			t.Errorf("step %q was accepted", step)
		}
	}
	step, _ := w.Password(ctx, from("203.0.113.1"), "admin", pass)
	w.at = w.at.Add(6 * time.Minute)
	if _, err := w.Code(ctx, from("203.0.113.1"), step, w.nextCode()); !refused(t, err).Expired {
		t.Error("the password step does not expire")
	}
}

func TestParallelGuessesAreCountedOneByOne(t *testing.T) {
	w := newWorld(t)
	v := from("203.0.113.1")
	var wg sync.WaitGroup
	var mu sync.Mutex
	checked := 0
	for range 30 {
		wg.Go(func() {
			_, err := w.Password(ctx, v, "admin", "guess")
			var r *Refusal
			if !errors.As(err, &r) {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if r.Wrong {
				checked++
			}
		})
	}
	wg.Wait()
	if checked != Tries {
		t.Errorf("%d of 30 parallel guesses were checked, want %d", checked, Tries)
	}
	if _, err := w.Password(ctx, v, "admin", pass); refused(t, err).Wrong {
		t.Error("the right password is checked during a block")
	}
	if _, err := w.Password(ctx, from("203.0.113.2"), "admin", pass); err != nil {
		t.Errorf("another network is blocked too: %v", err)
	}
}

// Someone who knows the password must not get endless tries at the code by typing the
// password again in between.
func TestTheRightPasswordDoesNotResetCodeTries(t *testing.T) {
	w := newWorld(t)
	v := from("203.0.113.1")
	wrong := 0
	for range 20 {
		step, err := w.Password(ctx, v, "admin", pass)
		if err != nil {
			break
		}
		if _, err := w.Code(ctx, v, step, "000000"); refused(t, err).Wrong {
			wrong++
		}
	}
	if wrong != Tries {
		t.Errorf("%d wrong codes were possible, want %d", wrong, Tries)
	}
}

func TestATrustedDeviceIsNotBlockedByItsNetwork(t *testing.T) {
	w := newWorld(t)
	home := from("203.0.113.1")
	s, err := w.login(home)
	if err != nil {
		t.Fatal(err)
	}
	for range Tries {
		w.Password(ctx, home, "admin", "guess")
	}
	if b, _ := w.Blocked(ctx, home); b == nil {
		t.Fatal("the network is not blocked")
	}
	mine := home
	mine.Device = s.Device
	if b, _ := w.Blocked(ctx, mine); b != nil {
		t.Error("the trusted device is blocked")
	}
	again, err := w.login(mine)
	if err != nil {
		t.Fatalf("the trusted device cannot log in: %v", err)
	}
	if again.Device != s.Device {
		t.Error("the device got a second entry")
	}
	for range Tries {
		w.Password(ctx, mine, "admin", "guess")
	}
	if b, _ := w.Blocked(ctx, mine); b == nil {
		t.Error("a trusted device may guess forever")
	}
	fake := from("203.0.113.1")
	fake.Device = "made-up"
	if b, _ := w.Blocked(ctx, fake); b == nil {
		t.Error("an invented device token avoids the block")
	}
}

func TestIPv6NetworksCountAsOne(t *testing.T) {
	w := newWorld(t)
	for _, ip := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2:ffff::3", "2001:db8:1:2::4", "2001:db8:1:2::5"} {
		w.Password(ctx, from(ip), "admin", "guess")
	}
	if b, _ := w.Blocked(ctx, from("2001:db8:1:2::99")); b == nil {
		t.Error("another address in the same network is not blocked")
	}
	if b, _ := w.Blocked(ctx, from("2001:db8:1:3::1")); b != nil {
		t.Error("a different network is blocked")
	}
}

func TestResettingTheLoginEndsEverySession(t *testing.T) {
	w := newWorld(t)
	s, err := w.login(from("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := w.store.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a.PasswordHash = HashPassword("another good password")
	if err := w.store.ReplaceAdmin(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Check(ctx, s.Token); !errors.Is(err, store.ErrNotFound) {
		t.Error("the old session still works")
	}
	if _, err := w.Password(ctx, from("203.0.113.1"), "admin", pass); !refused(t, err).Wrong {
		t.Error("the old password still works")
	}
}

func TestCodesCannotBeGuessedFromManyNetworks(t *testing.T) {
	w := newWorld(t)
	known, err := w.login(from("203.0.113.1"))
	if err != nil {
		t.Fatal(err)
	}
	// Someone has the password and a network of computers. Each one stays below its own limit.
	guess := func(i int) *Refusal {
		t.Helper()
		v := from(netip.AddrFrom4([4]byte{198, 51, byte(i >> 8), byte(i)}).String())
		step, err := w.Password(ctx, v, "admin", pass)
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.Code(ctx, v, step, "abcdef") // never right
		return refused(t, err)
	}
	for i := range codeTries {
		if r := guess(i); !r.Wrong {
			t.Fatalf("guess %d: %+v", i, r)
		}
	}
	if r := guess(codeTries); r.Wrong || !r.Until.After(w.at.Add(23*time.Hour)) {
		t.Fatalf("one more: %+v", r)
	}
	// The admin still gets in with a browser that logged in before.
	trusted := from("203.0.113.1")
	trusted.Device = known.Device
	if _, err := w.login(trusted); err != nil {
		t.Errorf("the admin is locked out: %v", err)
	}
	if _, err := w.login(from("203.0.113.9")); refused(t, err).Wrong {
		t.Error("a right code from an unknown browser must wait too, or guessing goes on")
	}
	w.at = w.at.Add(24 * time.Hour)
	if _, err := w.login(from("203.0.113.9")); err != nil {
		t.Errorf("the next day: %v", err)
	}
}

func TestABlockedNetworkDoesNotUseUpTheCodesOfOthers(t *testing.T) {
	w := newWorld(t)
	v := from("198.51.100.1")
	step, err := w.Password(ctx, v, "admin", pass)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 * codeTries {
		_, err := w.Code(ctx, v, step, "abcdef")
		refused(t, err)
	}
	if _, err := w.login(from("203.0.113.9")); err != nil {
		t.Errorf("another network: %v", err)
	}
}
