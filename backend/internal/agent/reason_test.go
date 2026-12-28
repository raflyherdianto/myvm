package agent

import (
	"testing"
	"time"
)

func TestReasonForStop(t *testing.T) {
	die := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return die.Add(-d) }
	cases := []struct {
		name string
		in   ending
		want Reason
	}{
		{"finished", ending{exit: 0}, Finished},
		{"error", ending{exit: 1}, Crashed},
		{"signal from inside the container", ending{exit: 143}, Crashed},
		{"memory limit", ending{exit: 137, oomAt: ago(50 * time.Millisecond)}, OutOfMemory},
		{"memory limit, seen only in the state", ending{exit: 137, oomFlag: true}, OutOfMemory},
		{"child killed for memory, parent gives up", ending{exit: 1, oomAt: ago(2 * time.Second)}, OutOfMemory},
		{"child killed for memory long ago", ending{exit: 1, oomAt: ago(time.Hour), oomFlag: true}, Crashed},
		{"child killed for memory, work still finished", ending{exit: 0, oomAt: ago(time.Second), oomFlag: true}, Finished},
		{"docker stop, clean exit", ending{exit: 0, signalAt: ago(time.Second), stopped: true}, StoppedOutside},
		{"docker stop, forced", ending{exit: 137, signalAt: ago(time.Millisecond), stopped: true}, StoppedOutside},
		{"docker stop with a long grace time", ending{exit: 0, signalAt: ago(5 * time.Minute), stopped: true}, StoppedOutside},
		{"docker kill or rm -f", ending{exit: 137, signalAt: ago(10 * time.Millisecond)}, StoppedOutside},
		{"ignored a signal yesterday, crashed today", ending{exit: 1, signalAt: ago(24 * time.Hour)}, Crashed},
		{"stopped from MyVM", ending{exit: 0, signalAt: ago(time.Second), stopped: true, askedAt: ago(2 * time.Second)}, StoppedByAdmin},
		{"stopped from MyVM, forced after its grace time", ending{exit: 137, signalAt: ago(time.Millisecond), stopped: true, askedAt: ago(2 * time.Minute)}, StoppedByAdmin},
		{"crashed just before MyVM could stop it", ending{exit: 1, askedAt: ago(time.Second)}, Crashed},
		{"stopped outside, long after MyVM asked", ending{exit: 0, stopped: true, askedAt: ago(time.Hour)}, StoppedOutside},
		{"not seen, killed", ending{exit: 137, unseen: true}, StoppedOutside},
		{"not seen, asked to stop", ending{exit: 143, unseen: true}, StoppedOutside},
		{"not seen, memory limit", ending{exit: 137, unseen: true, oomFlag: true}, OutOfMemory},
		{"not seen, error", ending{exit: 2, unseen: true}, Crashed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.in.at = die
			if got := c.in.reason(); got != c.want {
				t.Errorf("reason = %q, want %q", got, c.want)
			}
		})
	}
}
