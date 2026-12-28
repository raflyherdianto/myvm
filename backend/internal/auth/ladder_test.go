package auth

import (
	"testing"
	"time"

	"myvm/internal/store"
)

var noon = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

func TestLadderBlocksLongerEachTime(t *testing.T) {
	var b store.Block
	now := noon
	fiveTries := func() {
		t.Helper()
		for i := range 5 {
			if blocked(b, now) {
				t.Fatalf("try %d was already blocked", i+1)
			}
			b = try(b, now)
		}
		if !blocked(b, now) {
			t.Fatal("not blocked after five tries")
		}
	}
	fiveTries()
	if got := b.Until.Sub(now); got != 15*time.Minute {
		t.Errorf("first block = %v", got)
	}
	now = b.Until.Add(time.Second)
	fiveTries()
	if got := b.Until.Sub(now); got != 24*time.Hour {
		t.Errorf("second block = %v", got)
	}
	now = b.Until.Add(time.Second)
	fiveTries()
	if !b.Permanent || !blocked(b, now.Add(10*365*24*time.Hour)) {
		t.Error("the third block must stay")
	}
}

func TestTriesDuringABlockChangeNothing(t *testing.T) {
	var b store.Block
	for range 5 {
		b = try(b, noon)
	}
	if again := try(b, noon.Add(time.Minute)); again != b {
		t.Errorf("%+v became %+v", b, again)
	}
}

func TestRefundTakesBackOneTry(t *testing.T) {
	var b store.Block
	for range 3 {
		b = try(b, noon)
	}
	if b = refund(b, false); b.Fails != 2 {
		t.Errorf("fails = %d", b.Fails)
	}
	b = try(try(b, noon), noon)
	b = try(b, noon) // the fifth try starts the block
	if b = refund(b, true); blocked(b, noon) || b.Fails != 4 || b.Level != 0 {
		t.Errorf("%+v", b)
	}
	// Someone else's try started the block, so this refund must not lift it.
	b = try(b, noon)
	if b = refund(b, false); !blocked(b, noon) {
		t.Error("a refund lifted a block it did not cause")
	}
}

func TestOldFailuresAreForgotten(t *testing.T) {
	var b store.Block
	for range 4 {
		b = try(b, noon)
	}
	if b = try(b, noon.Add(25*time.Hour)); b.Fails != 1 {
		t.Errorf("fails = %d after a day", b.Fails)
	}
	for range 4 {
		b = try(b, noon.Add(25*time.Hour))
	}
	if b = try(b, noon.Add(40*24*time.Hour)); b.Level != 0 {
		t.Errorf("level = %d after a month", b.Level)
	}
}
