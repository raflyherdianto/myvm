package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"myvm/internal/totp"
	"myvm/internal/wire"
)

type lab struct {
	*Access
	t   *testing.T
	key []byte
	at  time.Time
}

// guard makes a VM with a code of its own.
func guard(t *testing.T, ceiling string) *lab {
	l := &lab{t: t, key: totp.NewSecret(), at: time.Now()}
	dir := t.TempDir()
	if err := WriteKey(dir, l.key, 0); err != nil {
		t.Fatal(err)
	}
	l.Access = l.open(dir, ceiling)
	return l
}

func (l *lab) open(dir, ceiling string) *Access {
	a := NewAccess(dir, ceiling, slog.New(slog.DiscardHandler))
	a.now = func() time.Time { return l.at }
	return a
}

func (l *lab) code(after time.Duration) string { return totp.Code(l.key, totp.StepAt(l.at.Add(after))) }

func (l *lab) wrong() string {
	for _, c := range []string{"000000", "111111", "222222", "333333"} {
		if _, ok := totp.Check(l.key, c, l.at, 0); !ok {
			return c
		}
	}
	panic("unlucky")
}

func (l *lab) unlock(mode, code string) string {
	l.t.Helper()
	grant, life, err := l.Unlock(mode, code, "")
	if err != nil || grant == "" || life != 30*time.Minute {
		l.t.Fatalf("Unlock = %q %v %v", grant, life, err)
	}
	return grant
}

func why(err error) string {
	var d *Denied
	if errors.As(err, &d) {
		return d.Why
	}
	if err != nil {
		return "other: " + err.Error()
	}
	return ""
}

func TestAccessEndsAfterExactly30Minutes(t *testing.T) {
	l := guard(t, "control")
	grant := l.unlock("control", l.code(0))
	start := l.at
	for _, c := range []struct {
		after time.Duration
		want  string
	}{{0, ""}, {30*time.Minute - time.Millisecond, ""}, {30 * time.Minute, "locked"}, {time.Minute, "locked"}} {
		l.at = start.Add(c.after)
		if got := why(l.Check(grant, "control")); got != c.want {
			t.Errorf("after %v: %q, want %q", c.after, got, c.want)
		}
	}
}

func TestChangingTheClockDoesNotExtendAccess(t *testing.T) {
	l := guard(t, "control")
	// Without the monotonic part, only the clock on the wall is left: as after a VM slept.
	l.at = l.at.Round(0)
	grant := l.unlock("control", l.code(0))
	l.at = l.at.Add(31 * time.Minute)
	if got := why(l.Check(grant, "control")); got != "locked" {
		t.Errorf("after the VM slept: %q", got)
	}
}

func TestACodeWorksOnceAlsoAfterARestart(t *testing.T) {
	l := guard(t, "control")
	code := l.code(0)
	l.unlock("control", code)
	if _, _, err := l.Unlock("control", code, ""); why(err) != "wrong" {
		t.Errorf("second use: %v", err)
	}
	if _, _, err := l.Unlock("control", l.code(-30*time.Second), ""); why(err) != "wrong" {
		t.Errorf("an older code after a newer one: %v", err)
	}
	again := l.open(l.dir, "control")
	if _, _, err := again.Unlock("control", code, ""); why(err) != "wrong" {
		t.Errorf("after a restart: %v", err)
	}
	l.at = l.at.Add(30 * time.Second)
	if _, _, err := again.Unlock("control", l.code(0), ""); err != nil {
		t.Errorf("the next code: %v", err)
	}
}

func TestARestartClosesAccess(t *testing.T) {
	l := guard(t, "control")
	grant := l.unlock("control", l.code(0))
	if got := why(l.open(l.dir, "control").Check(grant, "control")); got != "locked" {
		t.Error(got)
	}
}

func TestFiveWrongCodesBlockAlsoAfterARestart(t *testing.T) {
	l := guard(t, "control")
	fail := func(a *Access) *Denied {
		t.Helper()
		_, _, err := a.Unlock("control", l.wrong(), "")
		var d *Denied
		if !errors.As(err, &d) {
			t.Fatal(err)
		}
		return d
	}
	for left := 4; left > 0; left-- {
		if d := fail(l.Access); d.Why != "wrong" || d.Left != left {
			t.Fatalf("%+v, want %d left", d, left)
		}
	}
	if d := fail(l.Access); d.Why != "blocked" || d.For != 15*time.Minute {
		t.Fatalf("%+v", d)
	}
	again := l.open(l.dir, "control")
	l.at = l.at.Add(14 * time.Minute)
	if _, _, err := again.Unlock("control", l.code(0), ""); why(err) != "blocked" {
		t.Errorf("the right code during the block: %v", err)
	}
	l.at = l.at.Add(time.Minute)
	for range 4 {
		fail(again)
	}
	if d := fail(again); d.Why != "blocked" || d.For != 30*time.Minute {
		t.Errorf("the second block must be longer: %+v", d)
	}
	l.at = l.at.Add(30 * time.Minute)
	if _, _, err := again.Unlock("control", l.code(0), ""); err != nil {
		t.Fatal(err)
	}
	l.at = l.at.Add(time.Minute)
	if d := fail(again); d.Left != 4 {
		t.Errorf("a right code must clear the count: %+v", d)
	}
}

func TestBlocksGrowToADay(t *testing.T) {
	for blocks, want := range map[int]time.Duration{1: 15 * time.Minute, 2: 30 * time.Minute, 7: 16 * time.Hour, 8: 24 * time.Hour, 500: 24 * time.Hour} {
		if got := blockFor(blocks); got != want {
			t.Errorf("block %d lasts %v, want %v", blocks, got, want)
		}
	}
}

func TestAccessStaysBelowTheCeiling(t *testing.T) {
	l := guard(t, "control")
	if _, _, err := l.Unlock("terminal", l.code(0), ""); why(err) != "mode" {
		t.Errorf("terminal on a control VM: %v", err)
	}
	grant := l.unlock("control", l.code(0)) // the refusal above did not use the code
	if got := why(l.Check(grant, "terminal")); got != "mode" {
		t.Errorf("terminal on a control VM: %q", got)
	}
	// The owner lowers the mode and starts the agent again. Even a copied grant is useless.
	lower := l.open(l.dir, "monitor")
	lower.grants = l.grants
	if got := why(lower.Check(grant, "control")); got != "mode" {
		t.Error(got)
	}
	for _, mode := range []string{"", "monitor", "root", "Control"} {
		if _, _, err := l.Unlock(mode, l.code(0), ""); why(err) != "mode" {
			t.Errorf("mode %q: %v", mode, err)
		}
	}

	high := guard(t, "terminal")
	grant = high.unlock("terminal", high.code(0))
	if err := high.Check(grant, "control"); err != nil {
		t.Errorf("terminal access includes control: %v", err)
	}
	high.at = high.at.Add(30 * time.Second)
	grant = high.unlock("control", high.code(0))
	if got := why(high.Check(grant, "terminal")); got != "locked" {
		t.Errorf("control access used for the terminal: %q", got)
	}
}

func TestAccessOfAnotherVMDoesNotWork(t *testing.T) {
	a, b := guard(t, "control"), guard(t, "control")
	grant := a.unlock("control", a.code(0))
	for _, g := range []string{grant, "", "x", strings.Repeat("a", 43)} {
		if got := why(b.Check(g, "control")); got != "locked" {
			t.Errorf("%q: %q", g, got)
		}
	}
	if _, _, err := b.Unlock("control", a.code(0), ""); why(err) != "wrong" {
		t.Errorf("the code of another VM: %v", err)
	}
}

func TestLockingAndRenewing(t *testing.T) {
	l := guard(t, "control")
	first := l.unlock("control", l.code(0))
	l.at = l.at.Add(30 * time.Second)
	second, _, err := l.Unlock("control", l.code(0), first)
	if err != nil {
		t.Fatal(err)
	}
	if why(l.Check(first, "control")) != "locked" || l.Check(second, "control") != nil {
		t.Error("renewing must replace the old access")
	}
	l.Lock(second)
	if got := why(l.Check(second, "control")); got != "locked" {
		t.Error(got)
	}
}

func TestANewKeyEndsEverythingOld(t *testing.T) {
	l := guard(t, "control")
	grant := l.unlock("control", l.code(0))
	for range 5 {
		_, _, _ = l.Unlock("control", l.wrong(), "")
	}
	old := l.code(30 * time.Second)
	l.key = totp.NewSecret()
	step := totp.StepAt(l.at)
	if err := WriteKey(l.dir, l.key, step); err != nil { // another process: agent new-qr
		t.Fatal(err)
	}
	if got := why(l.Check(grant, "control")); got != "locked" {
		t.Errorf("open access after a new key: %q", got)
	}
	if _, _, err := l.Unlock("control", l.code(0), ""); why(err) != "wrong" {
		t.Errorf("the code that confirmed the key must not work again: %v", err)
	}
	l.at = l.at.Add(30 * time.Second)
	if _, _, err := l.Unlock("control", old, ""); why(err) != "wrong" {
		t.Errorf("the old key: %v", err)
	}
	if _, _, err := l.Unlock("control", l.code(0), ""); err != nil {
		t.Errorf("the owner made a new key on the VM, so the block is over: %v", err)
	}
}

func TestWithoutAKeyNothingOpens(t *testing.T) {
	l := &lab{t: t, key: totp.NewSecret(), at: time.Now()}
	a := l.open(t.TempDir(), "control")
	if a.HasKey() {
		t.Error("there is no key yet")
	}
	if _, _, err := a.Unlock("control", l.code(0), ""); why(err) != "no-key" {
		t.Error(err)
	}
	if got := why(a.Check("", "control")); got != "locked" {
		t.Error(got)
	}
}

func TestADamagedKeyOpensNothing(t *testing.T) {
	for _, text := range []string{"", "{}", `{"secret":""}`, `{"secret":"AAAA"}`, "not json"} {
		l := guard(t, "control")
		if err := os.WriteFile(filepath.Join(l.dir, keyFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := l.Unlock("control", totp.Code(nil, totp.StepAt(l.at)), ""); err == nil {
			t.Errorf("%q opened access", text)
		}
	}
}

func TestAccessStaysShutWhenTheUsedCodeCannotBeKept(t *testing.T) {
	l := guard(t, "control")
	if err := os.Mkdir(filepath.Join(l.dir, usedFile), 0o700); err != nil { // cannot be replaced by a file
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.dir, usedFile, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if grant, _, err := l.Unlock("control", l.code(0), ""); err == nil || grant != "" {
		t.Error("without a note of the used code, it would work twice")
	}
}

func TestOneCodeOpensOnceAlsoAtTheSameMoment(t *testing.T) {
	l := guard(t, "control")
	code := l.code(0)
	var opened atomic.Int32
	var tasks sync.WaitGroup
	for range 4 { // fewer than the wrong codes that block
		tasks.Go(func() {
			if _, _, err := l.Unlock("control", code, ""); err == nil {
				opened.Add(1)
			}
		})
	}
	tasks.Wait()
	if opened.Load() != 1 {
		t.Errorf("one code opened access %d times", opened.Load())
	}
}

func TestANewKeyRepairsDamagedFiles(t *testing.T) {
	l := guard(t, "control")
	if err := os.WriteFile(filepath.Join(l.dir, usedFile), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.Unlock("control", l.code(0), ""); err == nil {
		t.Error("nobody knows which codes were used, but access opened")
	}
	if err := WriteKey(l.dir, l.key, 0); err != nil {
		t.Fatal(err)
	}
	l.unlock("control", l.code(0))
}

func TestTheHubCannotWriteToTheTerminalOfTheOwner(t *testing.T) {
	name := "vm-2"
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(wire.EnrolAnswer{Name: name, Credential: "credential"})
	}))
	defer hub.Close()
	enrol := func() (string, error) {
		l, err := NewLink(strings.Replace(hub.URL, "http", "ws", 1))
		if err != nil {
			t.Fatal(err)
		}
		l.Token, l.Dir, l.Log = "token", t.TempDir(), slog.New(slog.DiscardHandler)
		_, err = l.enrol(context.Background())
		b, _ := os.ReadFile(filepath.Join(l.Dir, NameFile))
		return string(b), err
	}
	if got, err := enrol(); err != nil || got != "vm-2\n" {
		t.Errorf("%q %v", got, err)
	}
	name = "vm-2\x1b]52;c;cm0gLXJmIC8=\a" // would fill the clipboard when new-qr prints it
	if got, err := enrol(); err == nil || got != "" {
		t.Errorf("kept %q", got)
	}
}

func TestTheKeyIsShownOnlyDuringTheFirstEnrolment(t *testing.T) {
	l := &lab{t: t, at: time.Now()}
	a := l.open(t.TempDir(), "control")
	if _, err := a.NewKey("token"); why(err) != "no-offer" {
		t.Errorf("before enrolment: %v", err)
	}
	a.Offer("token")
	for _, token := range []string{"", "other"} {
		if _, err := a.NewKey(token); why(err) != "no-offer" {
			t.Errorf("token %q: %v", token, err)
		}
	}
	lost, err := a.NewKey("token")
	if err != nil {
		t.Fatal(err)
	}
	l.key, err = a.NewKey("token") // the page was loaded again before anything was confirmed
	if err != nil || string(lost) == string(l.key) {
		t.Fatal("a key that was shown but not confirmed is replaced", err)
	}
	if a.HasKey() {
		t.Error("the key counts only after it is confirmed")
	}
	if err := a.ConfirmKey("token", totp.Code(lost, totp.StepAt(l.at))); why(err) != "wrong" {
		t.Errorf("a code from the lost key: %v", err)
	}
	if err := a.ConfirmKey("other", l.code(0)); why(err) != "no-offer" {
		t.Errorf("confirmed by someone else: %v", err)
	}
	if err := a.ConfirmKey("token", l.code(0)); err != nil || !a.HasKey() {
		t.Fatal(err)
	}
	if _, err := a.NewKey("token"); why(err) != "no-offer" {
		t.Errorf("a second key: %v", err)
	}
	if _, _, err := a.Unlock("control", l.code(0), ""); why(err) != "wrong" {
		t.Errorf("the confirming code opened access: %v", err)
	}
	// A hub in the wrong hands could throw the agent out and let it enrol again.
	a.Offer("token")
	if _, err := a.NewKey("token"); why(err) != "no-offer" {
		t.Errorf("a new key after enrolling again: %v", err)
	}
}

func TestTheOfferEnds(t *testing.T) {
	l := &lab{t: t, at: time.Now()}
	a := l.open(t.TempDir(), "control")
	a.Offer("token")
	key, err := a.NewKey("token")
	if err != nil {
		t.Fatal(err)
	}
	l.at = l.at.Add(10 * time.Minute)
	if err := a.ConfirmKey("token", totp.Code(key, totp.StepAt(l.at))); why(err) != "no-offer" {
		t.Errorf("confirmed too late: %v", err)
	}
	if _, err := a.NewKey("token"); why(err) != "no-offer" {
		t.Errorf("asked too late: %v", err)
	}
	only := l.open(t.TempDir(), "monitor")
	only.Offer("token")
	if _, err := only.NewKey("token"); why(err) != "no-offer" {
		t.Errorf("a VM that only allows monitoring needs no key: %v", err)
	}
}
