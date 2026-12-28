package agent

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"myvm/internal/docker"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

// door plays the Docker proxy and notes every request.
type door struct {
	mu     sync.Mutex
	seen   []string
	status int
	body   string
}

func (d *door) RoundTrip(r *http.Request) (*http.Response, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seen = append(d.seen, r.Method+" "+r.URL.RequestURI())
	return &http.Response{StatusCode: d.status, Body: http.NoBody, Header: http.Header{}, Request: r}, nil
}

type answers struct{ *door }

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := a.door.RoundTrip(r)
	if a.body != "" {
		res.Body = readCloser{strings.NewReader(a.body)}
	}
	return res, err
}

type readCloser struct{ *strings.Reader }

func (readCloser) Close() error { return nil }

var container = strings.Repeat("ab", 32)

func desk(t *testing.T, ceiling string) (*Desk, *lab, *door) {
	l := guard(t, ceiling)
	d := &door{status: http.StatusNoContent}
	client := docker.NewClient(answers{d})
	quiet := slog.New(slog.DiscardHandler)
	return &Desk{Access: l.Access, Docker: client, Watcher: NewWatcher(client, func(Stop) {}, quiet), Changed: func() {}, Log: quiet}, l, d
}

func TestNoActionWithoutAccess(t *testing.T) {
	d, l, docker := desk(t, "control")
	other := guard(t, "control")
	old := l.unlock("control", l.code(0))
	l.at = l.at.Add(30 * time.Minute)
	for name, grant := range map[string]string{"none": "", "invented": strings.Repeat("x", 43), "of another VM": other.unlock("control", other.code(0)), "expired": old} {
		for _, do := range []string{"start", "stop", "restart"} {
			if a := d.Answer(context.Background(), wire.Ask{Do: do, Container: container, Grant: grant}); a.Why != "locked" {
				t.Errorf("%s with access %s: %+v", do, name, a)
			}
		}
	}
	only, m, _ := desk(t, "monitor")
	if a := only.Answer(context.Background(), wire.Ask{Do: "unlock", Mode: "control", Code: m.code(0)}); a.Why != "mode" || a.Grant != "" {
		t.Errorf("a VM that only allows monitoring: %+v", a)
	}
	if len(docker.seen) != 0 {
		t.Errorf("Docker was asked: %v", docker.seen)
	}
}

func TestActionsReachDockerWithAccess(t *testing.T) {
	d, l, docker := desk(t, "control")
	open := d.Answer(context.Background(), wire.Ask{Do: "unlock", Mode: "control", Code: l.code(0)})
	if open.Why != "" || open.Grant == "" || open.Seconds != 1800 {
		t.Fatalf("%+v", open)
	}
	for _, do := range []string{"start", "stop", "restart"} {
		if a := d.Answer(context.Background(), wire.Ask{Do: do, Container: container, Grant: open.Grant}); a.Why != "" {
			t.Errorf("%s: %+v", do, a)
		}
	}
	want := fmt.Sprintf("[POST /containers/%s/start POST /containers/%s/stop POST /containers/%s/restart]", container, container, container)
	if got := fmt.Sprint(docker.seen); got != want {
		t.Errorf("got %s", got)
	}
	docker.seen = nil
	for _, id := range []string{"", "web", "../images", container + "/exec", strings.ToUpper(container)} {
		if a := d.Answer(context.Background(), wire.Ask{Do: "stop", Container: id, Grant: open.Grant}); a.Why != "gone" {
			t.Errorf("container %q: %+v", id, a)
		}
	}
	for _, do := range []string{"", "remove", "exec", "Stop"} {
		if a := d.Answer(context.Background(), wire.Ask{Do: do, Container: container, Grant: open.Grant}); a.Why != "failed" {
			t.Errorf("%q: %+v", do, a)
		}
	}
	if len(docker.seen) != 0 {
		t.Errorf("Docker was asked: %v", docker.seen)
	}
	d.Answer(context.Background(), wire.Ask{Do: "lock", Grant: open.Grant})
	if a := d.Answer(context.Background(), wire.Ask{Do: "start", Container: container, Grant: open.Grant}); a.Why != "locked" {
		t.Errorf("after locking: %+v", a)
	}
}

func TestAnswersExplainWhatDockerSaid(t *testing.T) {
	d, l, docker := desk(t, "control")
	grant := l.unlock("control", l.code(0))
	for _, c := range []struct {
		status       int
		body         string
		why, details string
	}{
		{304, "", "", ""},
		{404, `{"message":"No such container"}`, "gone", ""},
		{403, `{"message":"this container is protected"}`, "protected", ""},
		{403, `{"message":"this VM only allows monitoring"}`, "mode", ""},
		{500, `{"message":"port 80 is already allocated"}`, "docker", "port 80 is already allocated"},
		{500, `{"message":"bad mount password=hunter2-very-secret"}`, "docker", "bad mount password=" + hidden},
	} {
		docker.status, docker.body = c.status, c.body
		if a := d.Answer(context.Background(), wire.Ask{Do: "start", Container: container, Grant: grant}); a.Why != c.why || a.Detail != c.details {
			t.Errorf("%d %s: %+v", c.status, c.body, a)
		}
	}
}

func TestAStopFromMyVMIsNotBlamedOnSomeoneElse(t *testing.T) {
	t.Parallel()
	f, client := startDocker(t)
	f.start(container)
	stops := make(chan Stop, 10)
	w := NewWatcher(client, func(s Stop) { stops <- s }, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = w.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	f.awaitStream()
	time.Sleep(200 * time.Millisecond)
	l := &lab{t: t, key: totp.NewSecret(), at: time.Now()}
	dir := t.TempDir()
	if err := WriteKey(dir, l.key, 0); err != nil {
		t.Fatal(err)
	}
	l.Access = l.open(dir, "control")
	d := &Desk{Access: l.Access, Docker: client, Watcher: w, Changed: func() {}, Log: slog.New(slog.DiscardHandler)}
	if a := d.Answer(ctx, wire.Ask{Do: "stop", Container: container, Grant: l.unlock("control", l.code(0))}); a.Why != "" {
		t.Fatalf("%+v", a)
	}
	if s := next(t, stops); s.Reason != StoppedByAdmin {
		t.Errorf("got %+v", s)
	}
}
