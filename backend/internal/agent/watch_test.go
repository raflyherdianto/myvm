package agent

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"myvm/internal/docker"
)

// fakeDocker is a small Docker with containers that start, log and stop on command.
type fakeDocker struct {
	t   *testing.T
	mu  sync.Mutex
	all map[string]*fakeContainer
	// history repeats after a reconnect, like Docker's own event buffer.
	history []docker.Event
	streams map[chan docker.Event]context.CancelFunc
	clock   time.Time
}

type fakeContainer struct {
	docker.Container
	log     []docker.Line
	stats   docker.Stats
	changed chan struct{} // closed and replaced on every change
}

func startDocker(t *testing.T) (*fakeDocker, *docker.Client) {
	t.Helper()
	f := &fakeDocker{t: t, all: map[string]*fakeContainer{}, streams: map[chan docker.Event]context.CancelFunc{}, clock: time.Now()}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", s.Listener.Addr().String())
	}}
	t.Cleanup(tr.CloseIdleConnections)
	return f, docker.NewClient(tr)
}

func (f *fakeDocker) now() time.Time { f.clock = f.clock.Add(time.Millisecond); return f.clock }

func (f *fakeDocker) emit(id, action string, attr docker.Attributes) {
	attr["name"], attr["image"] = "web", "shop:1"
	e := docker.Event{Action: action, Actor: docker.Actor{ID: id, Attributes: attr}, TimeNano: f.now().UnixNano()}
	f.history = append(f.history, e)
	for ch := range f.streams {
		ch <- e
	}
}

func (c *fakeContainer) change() { close(c.changed); c.changed = make(chan struct{}) }

func (f *fakeDocker) start(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.all[id]
	if c == nil {
		c = &fakeContainer{changed: make(chan struct{})}
		c.ID, c.Name, c.Config.Image, c.HostConfig.Memory = id, "/web", "shop:1", 512<<20
		f.all[id] = c
	}
	c.State = docker.State{Status: "running", Running: true, StartedAt: f.now(), FinishedAt: c.State.FinishedAt}
	c.change()
	f.emit(id, "start", docker.Attributes{})
}

func (f *fakeDocker) print(id string, lines ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range lines {
		f.all[id].log = append(f.all[id].log, docker.Line{At: f.now(), Text: l})
	}
	f.all[id].change()
}

func (f *fakeDocker) event(id, action string, attr docker.Attributes) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.emit(id, action, attr)
}

func (f *fakeDocker) die(id string, exit int, remove bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.all[id]
	c.State.Status, c.State.Running, c.State.ExitCode, c.State.FinishedAt = "exited", false, exit, f.now()
	c.change()
	f.emit(id, "die", docker.Attributes{"exitCode": fmt.Sprint(exit)})
	if remove {
		delete(f.all, id)
		f.emit(id, "destroy", docker.Attributes{})
	}
}

// dropStreams breaks the event connection; with forget Docker also loses its history.
func (f *fakeDocker) dropStreams(forget bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, cancel := range f.streams {
		cancel()
	}
	clear(f.streams)
	if forget {
		f.history = nil
	}
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	flush := w.(http.Flusher).Flush
	f.mu.Lock()
	switch {
	case parts[0] == "events":
		ctx, cancel := context.WithCancel(r.Context())
		ch := make(chan docker.Event, 100)
		var replay []docker.Event
		if since := parseStamp(r.FormValue("since")); !since.IsZero() {
			for _, e := range f.history {
				if !e.Time().Before(since) {
					replay = append(replay, e)
				}
			}
		}
		f.streams[ch] = cancel
		f.mu.Unlock()
		flush()
		enc := json.NewEncoder(w)
		for _, e := range replay {
			enc.Encode(e)
		}
		flush()
		for {
			select {
			case e := <-ch:
				enc.Encode(e)
				flush()
			case <-ctx.Done():
				return
			}
		}
	case parts[0] == "info":
		f.mu.Unlock()
		fmt.Fprint(w, `{"OperatingSystem":"Debian 13","NCPU":2}`)
	case parts[0] == "images":
		f.mu.Unlock()
		fmt.Fprint(w, `[{},{},{}]`)
	case parts[0] == "networks":
		f.mu.Unlock()
		fmt.Fprint(w, `[{"Name":"shop","Driver":"bridge"},{"Name":"host","Driver":"host"}]`)
	case len(parts) == 2:
		list := []docker.ListItem{}
		for _, c := range f.all {
			list = append(list, docker.ListItem{ID: c.ID, Names: []string{c.Name}, Image: c.Config.Image, State: c.State.Status})
		}
		f.mu.Unlock()
		json.NewEncoder(w).Encode(list)
	case f.all[parts[1]] == nil:
		f.mu.Unlock()
		http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
	case parts[2] == "stop" && r.Method == http.MethodPost:
		f.mu.Unlock()
		f.event(parts[1], "kill", docker.Attributes{"signal": "15"})
		f.die(parts[1], 143, false)
		f.event(parts[1], "stop", docker.Attributes{})
		w.WriteHeader(http.StatusNoContent)
	case parts[2] == "json":
		c := f.all[parts[1]].Container
		f.mu.Unlock()
		json.NewEncoder(w).Encode(c)
	case parts[2] == "stats":
		s := f.all[parts[1]].stats
		f.mu.Unlock()
		json.NewEncoder(w).Encode(s)
	case parts[2] == "logs":
		c := f.all[parts[1]]
		since, sent := parseStamp(r.FormValue("since")), 0
		w.Header().Set("Content-Type", "application/octet-stream")
		flush()
		for {
			for ; sent < len(c.log); sent++ {
				if l := c.log[sent]; !l.At.Before(since) {
					body := l.At.UTC().Format(time.RFC3339Nano) + " " + l.Text + "\n"
					head := make([]byte, 8)
					head[0] = 1
					binary.BigEndian.PutUint32(head[4:], uint32(len(body)))
					w.Write(append(head, body...))
				}
			}
			flush()
			follow, changed := r.FormValue("follow") == "1" && c.State.Running, c.changed
			f.mu.Unlock()
			if !follow {
				return
			}
			select {
			case <-changed:
			case <-r.Context().Done():
				return
			}
			f.mu.Lock()
		}
	default:
		f.mu.Unlock()
		http.NotFound(w, r)
	}
}

func parseStamp(s string) time.Time {
	var sec, nano int64
	if n, _ := fmt.Sscanf(s, "%d.%d", &sec, &nano); n != 2 {
		return time.Time{}
	}
	return time.Unix(sec, nano)
}

func watching(t *testing.T, d *docker.Client) chan Stop {
	t.Helper()
	stops := make(chan Stop, 100)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		NewWatcher(d, func(s Stop) { stops <- s }, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return stops
}

func (f *fakeDocker) awaitStream() {
	f.t.Helper()
	for range 500 {
		f.mu.Lock()
		n := len(f.streams)
		f.mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatal("the watcher never subscribed to events")
}

func next(t *testing.T, stops chan Stop) Stop {
	t.Helper()
	select {
	case s := <-stops:
		return s
	case <-time.After(8 * time.Second):
		t.Fatal("no stop was reported")
		return Stop{}
	}
}

func texts(s Stop) string {
	var all []string
	for _, l := range s.Logs {
		all = append(all, l.Text)
	}
	return strings.Join(all, ",")
}

func quiet(t *testing.T, stops chan Stop) {
	t.Helper()
	select {
	case s := <-stops:
		t.Fatalf("reported again: %+v", s)
	case <-time.After(settle + 300*time.Millisecond):
	}
}

func TestOutOfMemoryStopKeepsTheLastLogs(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	f.start("a")
	f.print("a", "loading", "heap 498 MB")
	f.event("a", "oom", docker.Attributes{})
	f.die("a", 137, false)
	s := next(t, stops)
	if s.Reason != OutOfMemory || s.ExitCode != 137 || texts(s) != "loading,heap 498 MB" || s.Name != "web" || s.MemoryLimit != 512<<20 || s.Missed {
		t.Fatalf("got %+v", s)
	}
}

func TestLogsSurviveRemovalOfTheContainer(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	f.start("a")
	f.print("a", "last words")
	time.Sleep(200 * time.Millisecond)
	f.die("a", 1, true)
	if s := next(t, stops); s.Reason != Crashed || texts(s) != "last words" {
		t.Fatalf("got %+v", s)
	}
}

func TestStopRequestIsNotAProblem(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	f.start("a")
	stops := watching(t, d)
	f.awaitStream()
	time.Sleep(200 * time.Millisecond)
	f.event("a", "kill", docker.Attributes{"signal": "15"})
	f.die("a", 143, false)
	f.event("a", "stop", docker.Attributes{})
	if s := next(t, stops); s.Reason != StoppedOutside {
		t.Fatalf("got %+v", s)
	}
}

func TestReloadSignalDoesNotHideACrash(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	f.start("a")
	f.event("a", "kill", docker.Attributes{"signal": "1"})
	f.die("a", 1, false)
	if s := next(t, stops); s.Reason != Crashed {
		t.Fatalf("got %+v", s)
	}
}

func TestEveryRunInARestartLoopHasItsOwnLogs(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	for i := range 3 {
		f.start("a")
		f.print("a", fmt.Sprint("run ", i))
		f.die("a", 1, false)
	}
	var got []string
	keys := map[string]bool{}
	for range 3 {
		s := next(t, stops)
		got = append(got, texts(s))
		keys[s.Key()] = true
	}
	slices.Sort(got)
	if strings.Join(got, "|") != "run 0|run 1|run 2" || len(keys) != 3 {
		t.Fatalf("logs = %q, keys = %v", got, keys)
	}
}

func TestStopsBeforeTheAgentStartedAreRecordedAsMissed(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	f.start("a")
	f.print("a", "old run")
	f.die("a", 1, false)
	f.start("a")
	f.print("a", "final run")
	f.die("a", 2, false)
	first := next(t, watching(t, d))
	if !first.Missed || first.Reason != Crashed || first.ExitCode != 2 || texts(first) != "final run" {
		t.Fatalf("got %+v", first)
	}
	if again := next(t, watching(t, d)); again.Key() != first.Key() {
		t.Fatalf("the same stop has two keys: %s and %s", first.Key(), again.Key())
	}
}

func TestSeenAndRecoveredStopShareAKey(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	f.start("a")
	f.die("a", 1, false)
	seen := next(t, stops)
	if recovered := next(t, watching(t, d)); recovered.Key() != seen.Key() {
		t.Fatalf("keys differ: %s and %s", seen.Key(), recovered.Key())
	}
}

func TestReconnectNeitherLosesNorRepeatsStops(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	f.start("a")
	f.print("a", "before")
	f.start("b")
	f.die("b", 1, false)
	next(t, stops)
	f.dropStreams(false)
	f.print("a", "during")
	f.die("a", 3, false)
	if s := next(t, stops); s.ContainerID != "a" || s.ExitCode != 3 || texts(s) != "before,during" || s.Missed {
		t.Fatalf("got %+v", s)
	}
	quiet(t, stops)
}

func TestStopIsFoundWhenDockerForgotTheEvent(t *testing.T) {
	t.Parallel()
	f, d := startDocker(t)
	stops := watching(t, d)
	f.awaitStream()
	f.start("a")
	f.print("a", "before")
	time.Sleep(100 * time.Millisecond)
	f.dropStreams(true)
	f.die("a", 4, false)
	f.mu.Lock()
	f.history = nil
	f.mu.Unlock()
	if s := next(t, stops); s.ExitCode != 4 || texts(s) != "before" || !s.Missed {
		t.Fatalf("got %+v", s)
	}
	quiet(t, stops)
}
