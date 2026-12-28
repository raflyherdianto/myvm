package auth

import (
	"time"

	"myvm/internal/store"
)

// Tries is how many failed logins are allowed before a block.
const Tries = 5

// blocks holds the length of the first and second block. The third one stays until it is
// removed with a command on the server.
var blocks = []time.Duration{15 * time.Minute, 24 * time.Hour}

const (
	forgetFails  = 24 * time.Hour
	forgetLevels = 30 * 24 * time.Hour
)

func blocked(b store.Block, now time.Time) bool { return b.Permanent || b.Until.After(now) }

// try counts a login attempt before it is checked. Counting first means that many guesses
// sent at the same moment still count one by one. A correct login takes its try back.
func try(b store.Block, now time.Time) store.Block {
	if blocked(b, now) {
		return b
	}
	if since := now.Sub(b.LastTry); since > forgetLevels {
		b.Level, b.Fails = 0, 0
	} else if since > forgetFails && b.Until.Before(now.Add(-forgetFails)) {
		b.Fails = 0
	}
	b.LastTry, b.Until = now, time.Time{}
	b.Fails++
	if b.Fails < Tries {
		return b
	}
	b.Fails = 0
	if b.Level < len(blocks) {
		b.Until = now.Add(blocks[b.Level])
	} else {
		b.Permanent = true
	}
	b.Level++
	return b
}

// refund takes back one try. causedBlock says that this very try started the block.
func refund(b store.Block, causedBlock bool) store.Block {
	switch {
	case causedBlock:
		b.Level, b.Fails = max(b.Level-1, 0), Tries-1
		b.Until, b.Permanent = time.Time{}, false
	case b.Fails > 0:
		b.Fails--
	}
	return b
}
