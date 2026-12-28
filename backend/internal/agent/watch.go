package agent

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"myvm/internal/docker"
)

const (
	keepLines = 200
	keepBytes = 64 << 10

	// settle is how long to wait after a stop for Docker's confirmation of a stop request.
	settle = 500 * time.Millisecond
	// drain is how long to wait for the last log lines of a stopped container.
	drain = 3 * time.Second
	// overlap repeats a little history after a reconnect, because Docker can deliver events
	// slightly out of order. Handling an event twice is harmless.
	overlap = 2 * time.Second
	// lookups limits simultaneous questions to Docker when many containers stop at once.
	lookups = 8
)

// Stop is the black box record of one container stop. It holds everything needed to explain
// the stop after the container itself is gone.
type Stop struct {
	ContainerID string
	Name        string
	Image       string
	At          time.Time
	Reason      Reason
	ExitCode    int
	MemoryLimit int64
	Logs        []docker.Line

	// Missed is true when the agent was not watching at that moment, so the reason is
	// worked out from what Docker still knows.
	Missed bool
	// Unmasked is true when the container's owner turned masking off for its logs.
	Unmasked bool
	// LogError says why Logs is empty when the logs could not be read.
	LogError string
}

// Key is the same for the same stop, also when it is found again after an agent restart.
func (s Stop) Key() string {
	return s.ContainerID + "@" + strconv.FormatInt(s.At.UnixMilli(), 10)
}

// Watcher follows the logs of running containers and reports every stop.
type Watcher struct {
	docker *docker.Client
	report func(Stop)
	log    *slog.Logger
	// Changed, when set, is called after every event. It must return quickly.
	Changed func()

	slots chan struct{}
	tasks sync.WaitGroup

	mu        sync.Mutex
	runs      map[string]*run      // running now
	closing   map[string]*run      // stopped, not reported yet
	stoppedAt map[string]time.Time // last known stop of each container
	last      time.Time            // time of the newest event
}

// NewWatcher calls report from several goroutines at once.
func NewWatcher(d *docker.Client, report func(Stop), log *slog.Logger) *Watcher {
	return &Watcher{
		docker: d, report: report, log: log,
		slots:     make(chan struct{}, lookups),
		runs:      map[string]*run{},
		closing:   map[string]*run{},
		stoppedAt: map[string]time.Time{},
	}
}

// run is one uninterrupted run of a container, from start to stop.
type run struct {
	id      string
	started time.Time // zero when the container was already running
	since   time.Time // where the logs of this run begin, if known
	tail    *tail
	cancel  context.CancelFunc
	ended   chan struct{} // closed when the container stops
	read    chan struct{} // closed when the logs are read to the end

	mu       sync.Mutex // guards the fields below
	name     string
	image    string
	memory   int64
	unmasked bool
	oomAt    time.Time
	signalAt time.Time
	askedAt  time.Time
	stopped  bool
	logErr   error
}

func (r *run) note(change func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change()
}

func (r *run) describe(c docker.Container) {
	r.image, r.memory, r.unmasked = c.Config.Image, c.HostConfig.Memory, c.Config.Labels[maskLabel] == "false"
}

// Asked notes that MyVM is about to stop a container, so that the stop is not blamed on
// someone else. Call the result when Docker refused after all.
func (w *Watcher) Asked(id string) (undo func()) {
	w.mu.Lock()
	r := w.runs[id]
	w.mu.Unlock()
	if r == nil {
		return func() {}
	}
	r.note(func() { r.askedAt = time.Now() })
	return func() { r.note(func() { r.askedAt = time.Time{} }) }
}

// Run watches until ctx ends and reconnects when the connection to Docker breaks.
func (w *Watcher) Run(ctx context.Context) error {
	defer w.tasks.Wait()
	wait := time.Second
	for {
		began := time.Now()
		err := w.watch(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		w.log.Warn("lost the connection to Docker", "error", err, "retry", wait)
		if !sleep(ctx, wait) {
			return ctx.Err()
		}
		wait = min(wait*2, 30*time.Second)
	}
}

// watch handles events until the event stream breaks. Log followers use ctx, not the
// stream's own context, so they survive a reconnect.
func (w *Watcher) watch(ctx context.Context) error {
	stream, cancel := context.WithCancel(ctx)
	defer cancel()
	w.mu.Lock()
	since := w.last
	w.mu.Unlock()
	if !since.IsZero() {
		since = since.Add(-overlap)
	}

	// Events are queued while the current containers are read, so that nothing falls
	// between the two.
	queue := make(chan docker.Event, 1024)
	ready := make(chan struct{})
	failed := make(chan error, 1)
	go func() {
		failed <- w.docker.Events(stream, since, func() { close(ready) }, func(e docker.Event) {
			select {
			case queue <- e:
			case <-stream.Done():
			}
		})
	}()
	select {
	case <-ready:
	case err := <-failed:
		return err
	}
	if err := w.sync(ctx); err != nil {
		return err
	}
	for {
		select {
		case e := <-queue:
			w.handle(ctx, e)
			if w.Changed != nil {
				w.Changed()
			}
		case err := <-failed:
			for len(queue) > 0 {
				w.handle(ctx, <-queue)
			}
			return err
		}
	}
}

// sync starts following containers that already run and records stops that nobody saw.
func (w *Watcher) sync(ctx context.Context) error {
	list, err := w.docker.List(ctx)
	if err != nil {
		return err
	}
	running := map[string]bool{}
	for _, item := range list {
		name := ""
		if len(item.Names) > 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}
		w.mu.Lock()
		_, known := w.runs[item.ID]
		w.mu.Unlock()
		switch item.State {
		case "running", "paused":
			running[item.ID] = true
			if !known {
				w.begin(ctx, &run{id: item.ID, name: name, image: item.Image}, true)
			}
		case "exited", "dead":
			if !known {
				w.tasks.Go(func() { w.recover(ctx, item.ID) })
			}
		}
	}

	// A followed container that is gone from the list usually has its stop event in the
	// queue. If no event comes, Docker forgot it, and the stop is worked out without it.
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, r := range w.runs {
		if !running[id] {
			w.tasks.Go(func() {
				if sleep(ctx, overlap) {
					w.end(ctx, r, time.Now(), -1)
				}
			})
		}
	}
	return nil
}

func (w *Watcher) handle(ctx context.Context, e docker.Event) {
	id, at, attr := e.Actor.ID, e.Time(), e.Actor.Attributes
	w.mu.Lock()
	if at.After(w.last) {
		w.last = at
	}
	r, closing, previous := w.runs[id], w.closing[id], w.stoppedAt[id]
	w.mu.Unlock()

	if e.Action == "start" {
		if r == nil && at.After(previous) {
			w.begin(ctx, &run{id: id, started: at, since: previous, name: attr["name"], image: attr["image"]}, false)
		}
		return
	}
	if e.Action == "stop" && closing != nil {
		closing.note(func() { closing.stopped = true })
		return
	}
	if e.Action == "destroy" {
		w.mu.Lock()
		delete(w.stoppedAt, id)
		w.mu.Unlock()
		return
	}
	if r == nil || at.Before(r.started) {
		return
	}
	switch e.Action {
	case "oom":
		r.note(func() { r.oomAt = at })
	case "kill":
		switch attr["signal"] {
		case "2", "3", "9", "15": // other signals often mean "reload"
			r.note(func() { r.signalAt = at })
		}
	case "rename":
		r.note(func() { r.name = strings.TrimPrefix(attr["name"], "/") })
	case "die":
		exit, err := strconv.Atoi(attr["exitCode"])
		if err != nil {
			exit = -1
		}
		w.end(ctx, r, at, exit)
	}
}

// begin follows the logs of a run. Speed matters here: a container started with --rm can be
// gone a moment later, so for a fresh start the logs are requested before anything else.
func (w *Watcher) begin(ctx context.Context, r *run, wasRunning bool) {
	ctx, r.cancel = context.WithCancel(ctx)
	r.tail = newTail(keepLines, keepBytes)
	r.ended, r.read = make(chan struct{}), make(chan struct{})
	w.mu.Lock()
	w.runs[r.id] = r
	w.mu.Unlock()

	describe := func() {
		c, err := w.inspect(ctx, r.id)
		if err != nil {
			return
		}
		r.note(func() {
			r.describe(c)
			if wasRunning {
				r.since = c.State.StartedAt
			}
		})
	}
	w.tasks.Go(func() {
		defer close(r.read)
		if wasRunning {
			describe()
		}
		w.follow(ctx, r)
	})
	if !wasRunning {
		w.tasks.Go(describe)
	}
}

// follow reads the logs until the container stops. Docker may end the stream earlier, for
// example when the proxy restarts; then it continues after the last line it has.
func (w *Watcher) follow(ctx context.Context, r *run) {
	since, wait := r.since, 200*time.Millisecond
	for {
		err := w.docker.Logs(ctx, r.id, docker.LogOptions{Follow: true, Tail: keepLines, Since: since}, func(l docker.Line) {
			if l.At.After(since) {
				since = l.At.Add(1)
			}
			r.tail.add(l)
		})
		r.note(func() { r.logErr = err })
		if errors.Is(err, docker.ErrNotFound) {
			return
		}
		select {
		case <-r.ended:
			return
		case <-ctx.Done():
			return
		case <-time.After(wait):
			wait = min(wait*2, 10*time.Second)
		}
	}
}

// end moves a run from running to closing and reports it once its last logs are in.
func (w *Watcher) end(ctx context.Context, r *run, at time.Time, exit int) {
	w.mu.Lock()
	if w.runs[r.id] != r {
		w.mu.Unlock()
		return // already ended
	}
	delete(w.runs, r.id)
	w.closing[r.id] = r
	w.stoppedAt[r.id] = at
	w.mu.Unlock()
	close(r.ended)
	w.tasks.Go(func() {
		defer func() {
			w.mu.Lock()
			if w.closing[r.id] == r {
				delete(w.closing, r.id)
			}
			w.mu.Unlock()
		}()
		w.finish(ctx, r, at, exit)
	})
}

func (w *Watcher) finish(ctx context.Context, r *run, at time.Time, exit int) {
	defer r.cancel()
	settled := time.After(settle)
	select {
	case <-r.read:
	case <-time.After(drain):
		w.log.Warn("the logs did not end in time", "container", r.id)
	case <-ctx.Done():
		return
	}
	select {
	case <-settled:
	case <-ctx.Done():
		return
	}

	c, err := w.inspect(ctx, r.id)
	exists := err == nil
	if ctx.Err() != nil {
		return
	}
	if exists {
		r.note(func() { r.describe(c) })
	}
	// Docker notes the end just before it sends the event. A later time belongs to a later
	// stop, which happens when a container keeps restarting.
	lag := at.Sub(c.State.FinishedAt)
	sameStop := exists && (exit < 0 || lag >= 0 && lag < 5*time.Second)
	e := ending{at: at, exit: exit}
	if sameStop && !c.State.Running {
		e.oomFlag, e.exit = c.State.OOMKilled, c.State.ExitCode
	}
	if sameStop {
		at = c.State.FinishedAt // the only time that is still known after an agent restart
	}

	r.mu.Lock()
	e.oomAt, e.signalAt, e.askedAt, e.stopped, e.unseen = r.oomAt, r.signalAt, r.askedAt, r.stopped, exit < 0
	s := Stop{
		ContainerID: r.id, Name: r.name, Image: r.image, MemoryLimit: r.memory,
		At: at, Reason: e.reason(), ExitCode: e.exit, Missed: exit < 0, Unmasked: r.unmasked,
	}
	logErr := r.logErr
	r.mu.Unlock()

	s.Logs = r.tail.lines()
	if logErr != nil && exists {
		if again, err := w.readLogs(ctx, r.id, r.since); err == nil {
			s.Logs, logErr = again, nil
		}
	}
	if exit >= 0 {
		// The next run may already have written to the same log.
		s.Logs = slices.DeleteFunc(s.Logs, func(l docker.Line) bool { return l.At.After(e.at) })
	}
	if logErr != nil && len(s.Logs) == 0 {
		s.LogError = logErr.Error()
	}
	w.report(s)
}

// recover records a stop that happened while the agent was not running.
func (w *Watcher) recover(ctx context.Context, id string) {
	c, err := w.inspect(ctx, id)
	if err != nil || c.State.Running || c.State.FinishedAt.Unix() <= 0 {
		return
	}
	at := c.State.FinishedAt
	w.mu.Lock()
	known := !w.stoppedAt[id].IsZero() && at.Sub(w.stoppedAt[id]) < 5*time.Second
	if !known {
		w.stoppedAt[id] = at
	}
	w.mu.Unlock()
	if known {
		return
	}
	e := ending{at: at, exit: c.State.ExitCode, oomFlag: c.State.OOMKilled, unseen: true}
	s := Stop{
		ContainerID: id, Name: strings.TrimPrefix(c.Name, "/"), Image: c.Config.Image,
		MemoryLimit: c.HostConfig.Memory, At: at, Reason: e.reason(), ExitCode: e.exit, Missed: true,
		Unmasked: c.Config.Labels[maskLabel] == "false",
	}
	if s.Logs, err = w.readLogs(ctx, id, c.State.StartedAt); err != nil {
		s.LogError = err.Error()
	}
	if ctx.Err() == nil {
		w.report(s)
	}
}

func (w *Watcher) inspect(ctx context.Context, id string) (docker.Container, error) {
	select {
	case w.slots <- struct{}{}:
		defer func() { <-w.slots }()
	case <-ctx.Done():
		return docker.Container{}, ctx.Err()
	}
	return w.docker.Inspect(ctx, id)
}

func (w *Watcher) readLogs(ctx context.Context, id string, since time.Time) ([]docker.Line, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := newTail(keepLines, keepBytes)
	err := w.docker.Logs(ctx, id, docker.LogOptions{Tail: keepLines, Since: since}, t.add)
	return t.lines(), err
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}
