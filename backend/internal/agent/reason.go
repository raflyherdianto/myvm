package agent

import "time"

// Reason says why a container stopped.
type Reason string

const (
	OutOfMemory    Reason = "oom"
	Crashed        Reason = "crash"
	Finished       Reason = "done"
	StoppedOutside Reason = "outside" // docker stop, compose down and the like
	StoppedByAdmin Reason = "manual"  // stopped or restarted from MyVM
)

const (
	// A process that reacts to a memory kill or a signal does so within this time.
	oomWindow    = 10 * time.Second
	signalWindow = 30 * time.Second
	askedWindow  = 3 * time.Minute // longer than any stop from MyVM can take
)

// ending is what is known about one stop.
type ending struct {
	at       time.Time
	exit     int
	oomAt    time.Time // last memory kill during this run
	oomFlag  bool      // Docker's own mark; it can also mean an earlier kill of a child process
	signalAt time.Time // last time someone asked Docker to end the container
	stopped  bool      // Docker confirmed a stop request
	askedAt  time.Time // when MyVM asked for it
	unseen   bool      // it happened while the agent was not watching
}

func (e ending) reason() Reason {
	switch {
	case e.stopped, e.within(e.signalAt, signalWindow):
		if e.within(e.askedAt, askedWindow) {
			return StoppedByAdmin
		}
		return StoppedOutside
	case e.exit == 0:
		return Finished
	case e.within(e.oomAt, oomWindow), e.oomFlag && e.exit == 137, e.oomFlag && e.oomAt.IsZero():
		return OutOfMemory
	case e.unseen && (e.exit == 137 || e.exit == 143 || e.exit == 130):
		// Nobody saw the request, but these codes almost always come from one.
		return StoppedOutside
	}
	return Crashed
}

func (e ending) within(t time.Time, d time.Duration) bool {
	return !t.IsZero() && e.at.Sub(t) <= d
}
