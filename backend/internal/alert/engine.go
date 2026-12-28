// Package alert notices problems, and tells the admin through Telegram or a webhook.
package alert

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"myvm/internal/secret"
	"myvm/internal/store"
)

// The kinds of alerts, see frontend/src/api/types.ts.
const (
	Stopped    = "container-stopped"
	Offline    = "vm-offline"
	DiskHigh   = "disk-high"
	RAMHigh    = "ram-high"
	CPUHigh    = "cpu-high"
	DockerDown = "docker-down"
)

const (
	checkEvery  = 10 * time.Second
	settle      = 15 * time.Second // how long to wait for news about a container that stopped
	steady      = time.Minute      // a container counts as recovered after running this long
	sameAgain   = 10 * time.Minute // at most one message in this time about a container that keeps restarting
	oldNews     = time.Hour        // a stop that Docker fixed longer ago is recorded without a message
	gather      = 2 * time.Second  // events this close together share a message
	afterStart  = 2 * time.Minute  // agents need a moment to connect again
	ramOver     = 5 * time.Minute
	cpuOver     = 10 * time.Minute
	dockerGone  = 2 * time.Minute
	diskBelow   = 2 // percent under the limit before the alert ends, so that it does not flicker
	useBelow    = 5
	windowSlack = 30 * time.Second
)

// VM is what the engine needs to know about a VM.
type VM struct {
	ID         string
	Name       string
	Created    time.Time
	LastSeen   time.Time
	Heard      time.Time // last measurement since the hub started, or zero
	Offline    bool
	DockerDown bool
	CPU        float64 // these are percentages
	RAM        float64
	Disk       float64
	Containers map[string]Container
}

type Container struct {
	State string
	Since time.Time
	Stop  *store.Stop // the last one, when it is not running
}

type Engine struct {
	store   *store.Store
	box     *secret.Box
	origin  string
	fleet   func(context.Context) ([]VM, error)
	changed func() // the list of alerts is different now
	log     *slog.Logger

	web      *http.Client
	telegram string
	now      func() time.Time
	started  time.Time
	checked  atomic.Int64 // when the last check succeeded, in milliseconds
	wake     chan struct{}

	// Only check uses these.
	since   map[string]held
	windows map[string]*window
	waiting map[int64]time.Time

	mu   sync.Mutex
	beat Beat
}

// held remembers since when something is true. About is what it is true for.
type held struct {
	about string
	at    time.Time
}

func New(s *store.Store, box *secret.Box, origin string, fleet func(context.Context) ([]VM, error), changed func(), log *slog.Logger) *Engine {
	return &Engine{
		store: s, box: box, origin: origin, fleet: fleet, changed: changed, log: log,
		web: newClient(isPublic), telegram: "https://api.telegram.org", now: time.Now, started: time.Now(), wake: make(chan struct{}, 1),
		since: map[string]held{}, windows: map[string]*window{}, waiting: map[int64]time.Time{},
	}
}

// Run works until ctx ends. news returns a channel that closes when something changed.
func (e *Engine) Run(ctx context.Context, news func() <-chan struct{}) {
	var running sync.WaitGroup
	running.Go(func() { e.watch(ctx, news) })
	running.Go(func() { e.deliver(ctx) })
	running.Go(func() { e.heartbeat(ctx) })
	running.Wait()
}

func (e *Engine) watch(ctx context.Context, news func() <-chan struct{}) {
	failing := false
	for {
		next := news()
		if err := e.check(ctx); err != nil && ctx.Err() == nil {
			if !failing {
				e.log.Error("could not check for problems", "error", err)
			}
			failing = true
		} else if failing {
			e.log.Info("checking for problems works again")
			failing = false
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return
		}
		select {
		case <-next:
		case <-time.After(checkEvery):
		case <-ctx.Done():
			return
		}
	}
}

// round is one look at everything.
type round struct {
	*Engine
	ctx   context.Context
	now   time.Time
	set   store.Settings
	tell  store.Tell
	open  map[string]store.Alert
	dirty bool
	err   error
}

func key(vmID, kind, subject string) string { return vmID + "/" + kind + "/" + subject }

func (e *Engine) check(ctx context.Context) error {
	set, err := e.store.Settings(ctx)
	if err != nil {
		return err
	}
	vms, err := e.fleet(ctx)
	if err != nil {
		return err
	}
	list, err := e.store.Alerts(ctx, 0)
	if err != nil {
		return err
	}
	now := e.now()
	r := &round{Engine: e, ctx: ctx, now: now, set: set, open: map[string]store.Alert{},
		tell: store.Tell{Do: true, Channels: channels(set), Now: now, Wait: gather}}
	known := map[string]VM{}
	for _, v := range vms {
		known[v.ID] = v
	}
	for _, a := range list {
		if _, ok := known[a.VMID]; !ok {
			r.close(a, false) // the VM was revoked
			continue
		}
		r.open[key(a.VMID, a.Kind, a.Subject)] = a
	}
	for _, v := range vms {
		r.vm(v)
	}
	r.stops(known)
	if r.dirty {
		e.changed()
		select {
		case e.wake <- struct{}{}:
		default:
		}
	}
	if r.err == nil {
		e.checked.Store(now.UnixMilli())
	}
	return r.err
}

func (r *round) keep(err error) bool {
	if err != nil {
		if r.err == nil {
			r.err = err
		}
		return false
	}
	r.dirty = true
	return true
}

func (r *round) close(a store.Alert, tell bool) {
	t := r.tell
	t.Do = tell
	if r.keep(r.store.CloseAlert(r.ctx, a.ID, t)) {
		delete(r.open, key(a.VMID, a.Kind, a.Subject))
		delete(r.since, key(a.VMID, a.Kind, a.Subject))
	}
}

// lasts reports whether a condition has been true for some time. A change of about starts
// the time again.
func (r *round) lasts(key, about string, is bool, long time.Duration) bool {
	if !is {
		delete(r.since, key)
		return false
	}
	h, ok := r.since[key]
	if !ok || h.about != about {
		h = held{about, r.now}
		r.since[key] = h
	}
	return r.now.Sub(h.at) >= long
}

// state opens and closes an alert about the VM itself.
func (r *round) state(v VM, kind string, starts, ends bool, value *float64, at time.Time) {
	a, open := r.open[key(v.ID, kind, v.Name)]
	switch {
	case open && ends:
		r.close(a, true)
	case !open && starts:
		_, err := r.store.OpenAlert(r.ctx, store.Alert{VMID: v.ID, Kind: kind, Subject: v.Name, Value: value, At: at}, 0, r.tell)
		r.keep(err)
	}
}

func (r *round) vm(v VM) {
	r.state(v, Offline, v.Offline && r.now.Sub(r.started) >= afterStart, !v.Offline, nil, v.LastSeen)
	docker := key(v.ID, DockerDown, v.Name)
	if v.Offline || v.Heard.IsZero() {
		// Nothing is known about it now, so nothing starts and nothing ends.
		delete(r.windows, v.ID)
		delete(r.since, docker)
		return
	}
	r.state(v, DockerDown, r.lasts(docker, "", v.DockerDown, dockerGone), !v.DockerDown, nil, r.now)

	w := r.windows[v.ID]
	if w == nil {
		w = &window{}
		r.windows[v.ID] = w
	}
	w.add(sample{v.Heard, v.CPU, v.RAM})
	r.state(v, DiskHigh, v.Disk >= float64(r.set.LimitDisk), v.Disk < float64(r.set.LimitDisk-diskBelow), &v.Disk, r.now)
	if ram, ok := w.average(r.now, ramOver, func(s sample) float64 { return s.ram }); ok {
		r.state(v, RAMHigh, ram >= float64(r.set.LimitRAM), ram < float64(r.set.LimitRAM-useBelow), &ram, r.now)
	}
	if cpu, ok := w.average(r.now, cpuOver, func(s sample) float64 { return s.cpu }); ok {
		r.state(v, CPUHigh, cpu >= float64(r.set.LimitCPU), cpu < float64(r.set.LimitCPU-useBelow), &cpu, r.now)
	}
	if v.DockerDown {
		return
	}
	for _, a := range r.open {
		if a.VMID == v.ID && a.Kind == Stopped {
			r.recover(v, a)
		}
	}
}

// recover looks if a container that stopped is well again.
func (r *round) recover(v VM, a store.Alert) {
	c, present := v.Containers[a.Subject]
	k := key(a.VMID, a.Kind, a.Subject)
	switch {
	case !present:
		r.close(a, false)
	case c.State == "exited" && c.Stop != nil && c.Stop.At.After(a.At) && !isProblem(c.Stop.Reason):
		r.close(a, false) // someone stopped it, or it finished
	case c.State == "running" && c.Since.After(a.At):
		if r.lasts(k, "running "+c.Since.String(), true, steady) {
			r.close(a, a.Note == "")
		}
	case c.State == "exited" && a.Note == "back":
		if r.lasts(k, "down", true, settle) && r.keep(r.store.StayedDown(r.ctx, a.ID, r.tell)) {
			delete(r.since, k)
		}
	default:
		delete(r.since, k)
	}
}

func isProblem(reason string) bool { return reason == "oom" || reason == "crash" }

// stops makes alerts for containers that stopped with an error since the last round.
func (r *round) stops(vms map[string]VM) {
	list, err := r.store.NewProblems(r.ctx)
	if err != nil {
		r.keep(err)
		return
	}
	still := map[int64]time.Time{}
	for _, s := range list {
		v, ok := vms[s.VMID]
		if !ok {
			continue
		}
		// Whether Docker starts it again is known with the next measurement.
		first, seen := r.waiting[s.ID]
		if !seen {
			first = r.now
		}
		if !v.Heard.After(first) && r.now.Sub(first) < settle {
			still[s.ID] = first
			continue
		}
		if err := r.stop(v, s); err != nil {
			r.keep(err)
			still[s.ID] = first
		}
	}
	r.waiting = still
}

func (r *round) stop(v VM, s store.Stop) error {
	k := key(v.ID, Stopped, s.Name)
	if _, open := r.open[k]; open {
		return r.store.StopSeen(r.ctx, s.ID)
	}
	code := float64(s.ExitCode)
	a := store.Alert{VMID: v.ID, Kind: Stopped, Subject: s.Name, Reason: s.Reason, Value: &code, At: s.At}
	c, present := v.Containers[s.Name]
	switch {
	case v.Offline || v.DockerDown:
		// What became of it is not known, so expect the worst.
	case !present:
		a.Note = "gone"
	case c.State == "restarting", (c.State == "running" || c.State == "paused") && c.Since.After(s.At):
		a.Note = "back"
	case c.Stop != nil && c.Stop.At.After(s.At) && !isProblem(c.Stop.Reason):
		a.Note = "back" // and after that someone stopped it
		a.ResolvedAt = &r.now
	}
	if a.Note == "gone" {
		a.ResolvedAt = &r.now
	}
	t := r.tell
	t.Do = !s.At.Before(v.Created) // stops from before MyVM came are history, not news
	if t.Do && a.Note != "" {
		last, err := r.store.LastTold(r.ctx, v.ID, Stopped, s.Name)
		if err != nil {
			return err
		}
		t.Do = r.now.Sub(s.At) < oldNews && r.now.Sub(last) >= sameAgain
	}
	a, err := r.store.OpenAlert(r.ctx, a, s.ID, t)
	if err != nil {
		return err
	}
	r.dirty = true
	if a.ResolvedAt == nil {
		r.open[k] = a
	}
	return nil
}

type sample struct {
	at       time.Time
	cpu, ram float64
}

// window holds the measurements of the last minutes.
type window struct{ samples []sample }

func (w *window) add(s sample) {
	if n := len(w.samples); n > 0 && !s.at.After(w.samples[n-1].at) {
		return
	}
	w.samples = append(w.samples, s)
	old := 0
	for old < len(w.samples) && s.at.Sub(w.samples[old].at) > cpuOver+time.Minute {
		old++
	}
	w.samples = append(w.samples[:0], w.samples[old:]...)
}

// average is only known when the measurements cover the whole time.
func (w *window) average(now time.Time, over time.Duration, of func(sample) float64) (float64, bool) {
	from, sum, n := now.Add(-over), 0.0, 0
	if len(w.samples) == 0 || w.samples[0].at.After(from.Add(windowSlack)) {
		return 0, false
	}
	for _, s := range w.samples {
		if !s.at.Before(from) {
			sum += of(s)
			n++
		}
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}
