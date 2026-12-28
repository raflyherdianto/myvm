//go:build db

package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/store/storetest"
	"myvm/internal/wire"
)

var ctx = context.Background()

const botToken = "123456789:AAsampleonlysampleonlysampleonlysample"

// world is an engine with a clock of its own, one VM, and a pretend Telegram and webhook.
type world struct {
	*Engine
	t     *testing.T
	admin string
	vm    VM
	at    time.Time
	n     int

	mu     sync.Mutex
	status int
	reply  string
	got    []string // messages that arrived
	paths  []string
}

func open(t *testing.T) *world {
	s, admin := storetest.New(t)
	box, err := secret.NewBox(strings.Repeat("k", 40))
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.EnrolHub(ctx, "vm-1", []byte("c"))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, admin: admin, at: v.Created.Add(time.Hour).Truncate(time.Second), status: 200, reply: `{"ok":true,"result":{}}`}
	w.vm = VM{ID: v.ID, Name: v.Name, Created: v.Created, CPU: 10, RAM: 20, Disk: 30, Containers: map[string]Container{}}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.mu.Lock()
		defer w.mu.Unlock()
		w.paths = append(w.paths, r.URL.Path)
		if w.status == 200 && strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var m struct{ Text string }
			_ = json.Unmarshal(b, &m)
			w.got = append(w.got, m.Text)
		} else if w.status == 200 {
			w.got = append(w.got, string(b))
		}
		out.WriteHeader(w.status)
		_, _ = out.Write([]byte(w.reply))
	}))
	t.Cleanup(server.Close)
	w.Engine = New(s, box, "https://myvm.example.com", func(context.Context) ([]VM, error) { return []VM{w.vm}, nil }, func() {}, slog.New(slog.DiscardHandler))
	w.Engine.now = func() time.Time { return w.at }
	w.Engine.started = w.at
	w.Engine.telegram = server.URL
	w.Engine.web = newClient(func(netip.Addr) bool { return true })
	if err := w.Save(ctx, choice()); err != nil {
		t.Fatal(err)
	}
	return w
}

func choice() Choice {
	return Choice{Lang: "en", TelegramOn: true, TelegramToken: botToken, TelegramChat: "-100123", LimitDisk: 85, LimitRAM: 90, LimitCPU: 90}
}

// pass lets time go by. The VM reports every 10 seconds while it is connected.
func (w *world) pass(d time.Duration) {
	w.t.Helper()
	for end := w.at.Add(d); w.at.Before(end); {
		w.at = w.at.Add(10 * time.Second)
		if !w.vm.Offline {
			w.vm.Heard, w.vm.LastSeen = w.at, w.at
		}
		if err := errors.Join(w.check(ctx), w.send(ctx)); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) stopped(name, reason string, code int) store.Stop {
	w.t.Helper()
	w.n++
	s, _, err := w.store.AddStop(ctx, w.vm.ID, fmt.Sprint(w.n), wire.Stop{Name: name, At: w.at.UnixMilli(), Reason: reason, ExitCode: code, Logs: []wire.Line{}, RAM: []wire.Point{}})
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *world) down(name, reason string, code int) {
	s := w.stopped(name, reason, code)
	w.vm.Containers[name] = Container{State: "exited", Since: w.at, Stop: &s}
}

func (w *world) running(name string) {
	w.vm.Containers[name] = Container{State: "running", Since: w.at.Add(100 * time.Millisecond)}
}

// told returns the first lines of the messages since the last call.
func (w *world) told() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := []string{}
	for _, m := range w.got {
		first, _, _ := strings.Cut(m, "\n")
		out = append(out, first)
	}
	w.got = nil
	return out
}

func (w *world) expect(messages ...string) {
	w.t.Helper()
	if got := w.told(); !slices.Equal(got, messages) {
		w.t.Errorf("messages:\n got  %q\n want %q", got, messages)
	}
}

func (w *world) list() []store.Alert {
	w.t.Helper()
	l, err := w.store.Alerts(ctx, 50)
	if err != nil {
		w.t.Fatal(err)
	}
	return l
}

func TestAContainerThatStaysDownIsReportedOnceAndWhenItIsBack(t *testing.T) {
	w := open(t)
	w.running("web")
	w.pass(time.Minute)
	w.expect()
	w.down("web", "oom", 137)
	w.pass(10 * time.Minute)
	w.expect("web on vm-1 stopped: out of memory.")
	if l := w.list(); len(l) != 1 || l[0].ResolvedAt != nil || !slices.Equal(l[0].SentTo, []string{Telegram}) || l[0].Reason != "oom" || *l[0].Value != 137 {
		t.Errorf("%+v", l)
	}
	w.running("web")
	w.pass(50 * time.Second)
	w.expect() // it may stop again right away
	w.pass(30 * time.Second)
	w.expect("web on vm-1 is running again after 11 minutes.")
	w.pass(10 * time.Minute)
	w.expect()
	if l := w.list(); len(l) != 1 || l[0].ResolvedAt == nil {
		t.Errorf("%+v", l)
	}
}

func TestAContainerThatKeepsRestartingSendsOneMessageInTenMinutes(t *testing.T) {
	w := open(t)
	crash := func() {
		w.stopped("loop", "crash", 1)
		w.vm.Containers["loop"] = Container{State: "restarting", Since: w.at}
		w.pass(20 * time.Second)
		w.running("loop")
		w.pass(20 * time.Second)
	}
	for range 45 { // half an hour
		crash()
	}
	w.expect("loop on vm-1 stopped with an error (exit code 1). Docker started it again.")
	w.pass(2 * time.Minute)
	w.expect() // that it runs well now is on the page
	if l := w.list(); len(l) != 1 || l[0].ResolvedAt == nil || l[0].Note != "back" {
		t.Errorf("%+v", l)
	}
	crash()
	w.expect("loop on vm-1 stopped with an error (exit code 1). Docker started it again.")
	w.pass(3 * time.Minute)
	crash()
	w.pass(3 * time.Minute)
	w.expect()
	if l := w.list(); len(l) != 3 {
		t.Errorf("%d alerts, the quiet one has to be on the page too", len(l))
	}
	w.pass(10 * time.Minute)
	crash()
	w.expect("loop on vm-1 stopped with an error (exit code 1). Docker started it again.")
}

func TestAContainerThatStopsRestartingIsReportedAgain(t *testing.T) {
	w := open(t)
	w.stopped("web", "crash", 1)
	w.running("web")
	w.pass(30 * time.Second)
	w.down("web", "crash", 1)
	w.pass(time.Minute)
	w.expect("web on vm-1 stopped with an error (exit code 1). Docker started it again.", "web on vm-1 stopped with an error (exit code 1).")
	w.running("web")
	w.pass(2 * time.Minute)
	if got := w.told(); len(got) != 1 || !strings.Contains(got[0], "running again") {
		t.Errorf("%q", got)
	}
}

func TestStoppedOnPurposeOrFinishedIsNoProblem(t *testing.T) {
	w := open(t)
	w.down("backup", "done", 0)
	w.down("web", "manual", 137)
	w.pass(5 * time.Minute)
	if l := w.list(); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	w.down("api", "crash", 1)
	w.pass(time.Minute)
	w.told()
	w.down("api", "manual", 0) // the admin started it and stopped it again
	w.pass(time.Minute)
	delete(w.vm.Containers, "api")
	w.pass(time.Minute)
	w.expect()
	if l := w.list(); len(l) != 1 || l[0].ResolvedAt == nil {
		t.Errorf("%+v", l)
	}
}

func TestARemovedContainerIsReportedAndClosed(t *testing.T) {
	w := open(t)
	w.stopped("job", "crash", 2)
	w.pass(time.Minute)
	w.expect("job on vm-1 stopped with an error (exit code 2). The container was removed.")
	if l := w.list(); len(l) != 1 || l[0].ResolvedAt == nil || l[0].Note != "gone" {
		t.Errorf("%+v", l)
	}
	w.down("api", "crash", 1)
	w.pass(time.Minute)
	w.told()
	delete(w.vm.Containers, "api")
	w.pass(time.Minute)
	w.expect() // removing it is an answer to the message
	if l := w.list(); l[0].ResolvedAt == nil {
		t.Errorf("%+v", l)
	}
}

func TestOldStopsAreNotNews(t *testing.T) {
	w := open(t)
	now := w.at
	w.at = w.vm.Created.Add(-time.Hour)
	w.down("old", "crash", 1)
	w.at = now
	w.pass(time.Minute)
	w.expect()
	if l := w.list(); len(l) != 1 || l[0].ResolvedAt != nil {
		t.Errorf("a container that was down before is still a problem: %+v", l)
	}
}

func TestAVMThatDisconnects(t *testing.T) {
	w := open(t)
	w.vm.Offline, w.vm.LastSeen = true, w.at.Add(-time.Minute)
	w.pass(time.Minute)
	w.expect() // MyVM just started, the agent gets some time
	w.pass(2 * time.Minute)
	w.expect("vm-1 is disconnected. MyVM no longer receives data from it.")
	w.vm.Disk = 99 // from before it disconnected
	w.pass(time.Hour)
	w.expect()
	w.vm.Offline, w.vm.Disk = false, 30
	w.pass(time.Minute)
	w.expect("vm-1 is connected again after 1 hour.")
}

func TestLimits(t *testing.T) {
	w := open(t)
	w.vm.Disk = 84.9
	w.pass(time.Minute)
	w.expect()
	for i := range 20 { // around the limit
		w.vm.Disk = 85.2 - float64(i%2)
		w.pass(10 * time.Second)
	}
	w.expect("Storage of vm-1 has reached 85%.")
	w.vm.Disk = 82
	w.pass(20 * time.Second)
	w.expect("Storage of vm-1 is below the limit again.")

	w.vm.RAM = 97
	w.pass(3 * time.Minute)
	w.expect() // a short peak
	w.pass(5 * time.Minute)
	w.expect("RAM of vm-1 was at 92% for 5 minutes.")
	w.vm.RAM = 40
	w.pass(5 * time.Minute)
	w.expect("RAM of vm-1 is below the limit again.")

	w.vm.CPU = 100
	w.pass(8 * time.Minute)
	w.expect()
	w.pass(3 * time.Minute)
	if got := w.told(); len(got) != 1 || !strings.HasPrefix(got[0], "CPU of vm-1 was at 9") {
		t.Errorf("%q", got)
	}
	w.vm.CPU = 5
	w.pass(10 * time.Minute)
	w.expect("CPU of vm-1 is below the limit again.")
	for _, a := range w.list() {
		if a.ResolvedAt == nil {
			t.Errorf("still open: %+v", a)
		}
	}
}

func TestDockerThatDoesNotAnswer(t *testing.T) {
	w := open(t)
	w.down("web", "crash", 1)
	w.pass(time.Minute)
	w.told()
	w.vm.DockerDown, w.vm.Containers = true, map[string]Container{}
	w.pass(time.Minute)
	w.expect()
	w.pass(2 * time.Minute)
	w.expect("Docker on vm-1 does not answer.")
	w.vm.DockerDown = false
	w.vm.Containers["web"] = Container{State: "exited"}
	w.pass(time.Minute)
	w.expect("Docker on vm-1 answers again.")
	if open := slices.DeleteFunc(w.list(), func(a store.Alert) bool { return a.ResolvedAt != nil }); len(open) != 1 || open[0].Kind != Stopped {
		t.Errorf("the container is still down: %+v", open)
	}
}

func TestMessagesWaitForTheConnectionAndArriveOnce(t *testing.T) {
	w := open(t)
	w.status, w.reply = 500, `{}`
	w.down("web", "crash", 1)
	w.down("api", "crash", 1)
	w.pass(5 * time.Minute)
	tries := len(w.paths)
	if tries < 3 || tries > 8 {
		t.Errorf("%d tries in 5 minutes", tries)
	}
	if l := w.list(); len(l) != 2 || len(l[0].SentTo) != 0 || len(l[0].FailedTo) != 0 {
		t.Errorf("%+v", l)
	}
	// MyVM restarts in the meantime.
	again := New(w.store, w.box, w.origin, w.fleet, func() {}, w.log)
	again.now, again.web, again.telegram, again.started = w.Engine.now, w.web, w.telegram, w.at
	w.Engine = again
	w.status, w.reply = 200, `{"ok":true}`
	w.pass(15 * time.Minute)
	w.mu.Lock()
	all := strings.Join(w.got, "\n")
	w.mu.Unlock()
	if got := w.told(); len(got) != 1 || strings.Count(all, "stopped with an error") != 2 || strings.Count(all, "minutes ago") != 2 {
		t.Errorf("%q", all)
	}
	if l := w.list(); len(l) != 2 || !slices.Equal(l[0].SentTo, []string{Telegram}) {
		t.Errorf("%+v", l)
	}
}

func TestAMessageThatCannotArriveIsShownAsFailed(t *testing.T) {
	w := open(t)
	w.status, w.reply = 401, `{"ok":false}`
	w.down("web", "crash", 1)
	w.pass(5 * time.Minute)
	if len(w.paths) != 1 {
		t.Errorf("%d tries with a wrong token", len(w.paths))
	}
	if l := w.list(); len(l) != 1 || !slices.Equal(l[0].FailedTo, []string{Telegram}) || len(l[0].SentTo) != 0 {
		t.Errorf("%+v", l)
	}
}

func TestTheWebhookGetsTheFactsAndCannotReachTheInside(t *testing.T) {
	w := open(t)
	c := choice()
	c.TelegramOn, c.WebhookOn, c.WebhookURL = false, true, "https://hooks.example.com/secret-path"
	if err := w.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	// The pretend server stands on this computer, so its address could never be saved.
	server := w.telegram
	err := w.store.ChangeSettings(ctx, func(s *store.Settings) error {
		s.WebhookURL = w.box.Seal([]byte(server+"/hook"), webhookPurpose)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w.down("web", "crash", 3)
	w.pass(time.Minute)
	w.mu.Lock()
	got := slices.Clone(w.got)
	w.got = nil
	w.mu.Unlock()
	var m struct {
		Text, Content string
		Alerts        []struct {
			Kind, State, VM, Container, Reason, URL string
			Value                                   float64
		}
	}
	if len(got) != 1 || json.Unmarshal([]byte(got[0]), &m) != nil || m.Text == "" || m.Text != m.Content || len(m.Alerts) != 1 {
		t.Fatalf("%q", got)
	}
	if a := m.Alerts[0]; a.Kind != Stopped || a.State != "open" || a.VM != "vm-1" || a.Container != "web" || a.Reason != "crash" || a.Value != 3 || !strings.HasSuffix(a.URL, "/vms/vm-1/containers/web") {
		t.Errorf("%+v", a)
	}

	w.web = newClient(isPublic)
	reached := len(w.paths)
	w.down("api", "crash", 1)
	w.pass(time.Minute)
	if len(w.paths) != reached {
		t.Error("an internal address was reached")
	}
	if l := w.list(); !slices.Equal(l[0].FailedTo, []string{Webhook}) {
		t.Errorf("%+v", l[0])
	}
}

func TestSecretsStayInside(t *testing.T) {
	w := open(t)
	c := choice()
	c.WebhookOn, c.WebhookURL = true, "https://hooks.example.com/secret-path"
	if err := w.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SetHeartbeat(ctx, "https://hc.example.com/secret-ping"); err != nil {
		t.Fatal(err)
	}
	v, err := w.Show(ctx)
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := json.Marshal(v)
	set, _ := w.store.Settings(ctx)
	for _, hidden := range []string{botToken, "AAsample", "secret-path", "secret-ping"} {
		if bytes.Contains(shown, []byte(hidden)) {
			t.Errorf("the page gets %s", hidden)
		}
		for _, b := range [][]byte{set.TelegramToken, set.WebhookURL, set.HeartbeatURL} {
			if bytes.Contains(b, []byte(hidden)) {
				t.Errorf("%s is stored in plain text", hidden)
			}
		}
	}
	if !v.TelegramSaved || v.WebhookHost != "hooks.example.com" || v.HeartbeatHost != "hc.example.com" {
		t.Errorf("%+v", v)
	}
	// Saving without typing them again keeps them.
	c.TelegramToken, c.WebhookURL, c.LimitDisk = "", "", 70
	if err := w.Save(ctx, c); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.Show(ctx); !v.TelegramSaved || v.WebhookHost != "hooks.example.com" || v.LimitDisk != 70 {
		t.Errorf("%+v", v)
	}
}

func TestSettingsThatCannotWorkAreRefused(t *testing.T) {
	w := open(t)
	if _, err := w.SetHeartbeat(ctx, "http://127.0.0.1/x"); err == nil {
		t.Error("an internal heartbeat address was saved")
	}
	for field, change := range map[string]func(*Choice){
		"lang":          func(c *Choice) { c.Lang = "xx" },
		"limitDisk":     func(c *Choice) { c.LimitDisk = 100 },
		"limitRam":      func(c *Choice) { c.LimitRAM = 0 },
		"limitCpu":      func(c *Choice) { c.LimitCPU = 49 },
		"telegramToken": func(c *Choice) { c.TelegramToken = "abc/../x" },
		"telegramChat":  func(c *Choice) { c.TelegramChat = "" },
		"webhookUrl":    func(c *Choice) { c.WebhookURL = "https://192.168.1.4/x" },
	} {
		c := choice()
		change(&c)
		var wrong *Wrong
		if err := w.Save(ctx, c); !errors.As(err, &wrong) || wrong.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	c := choice()
	c.WebhookOn = true // without an address
	if err := w.Save(ctx, c); err == nil {
		t.Error("a webhook without an address was turned on")
	}
}

func TestTryAndFindingTheChat(t *testing.T) {
	w := open(t)
	out, err := w.Try(ctx, choice())
	if err != nil || len(out) != 1 || out[Telegram] != "" {
		t.Errorf("%v %v", out, err)
	}
	w.expect("Test message from MyVM. Alerts will arrive here.")
	w.status, w.reply = 400, `{"ok":false,"description":"Bad Request: chat not found"}`
	if out, _ := w.Try(ctx, choice()); out[Telegram] != "chat" {
		t.Errorf("%v", out)
	}
	w.status, w.reply = 200, `{"ok":true,"result":[
		{"message":{"chat":{"id":42,"first_name":"Ann","last_name":"B"}}},
		{"my_chat_member":{"chat":{"id":-1001,"title":"Servers"}}},
		{"message":{"chat":{"id":42,"first_name":"Ann","last_name":"B"}}}]}`
	chats, err := w.Chats(ctx, "")
	if err != nil || !slices.Equal(chats, []Chat{{"42", "Ann B"}, {"-1001", "Servers"}}) {
		t.Errorf("%+v %v", chats, err)
	}
}

func TestTheHeartbeatIsSilentWhenMyVMIsNotWell(t *testing.T) {
	w := open(t)
	calls := func() (n int) {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, p := range w.paths {
			if p == "/ping" {
				n++
			}
		}
		return n
	}
	err := w.store.ChangeSettings(ctx, func(s *store.Settings) error {
		s.HeartbeatURL = w.box.Seal([]byte(w.telegram+"/ping"), heartbeatPurpose)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.beatOnce(ctx); !errors.Is(err, errNotWell) || calls() != 0 {
		t.Errorf("before the first check: %v, %d calls", err, calls())
	}
	w.pass(10 * time.Second)
	if b, err := w.beatOnce(ctx); err != nil || b.Why != "" || calls() != 1 {
		t.Errorf("%+v %v, %d calls", b, err, calls())
	}
	w.at = w.at.Add(61 * time.Second) // the checks hang
	if _, err := w.beatOnce(ctx); !errors.Is(err, errNotWell) || calls() != 1 {
		t.Errorf("without checks: %v, %d calls", err, calls())
	}
	w.pass(10 * time.Second)
	w.store.Close() // no database
	if err := w.check(ctx); err == nil {
		t.Error("a check without a database succeeded")
	}
	if _, err := w.beatOnce(ctx); err == nil || calls() != 1 {
		t.Errorf("without a database: %v, %d calls", err, calls())
	}
}
