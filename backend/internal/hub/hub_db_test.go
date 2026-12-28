//go:build db

package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"myvm/internal/agent"
	"myvm/internal/auth"
	"myvm/internal/config"
	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/store/storetest"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

const (
	origin     = "https://myvm.example.com"
	pass       = "four unrelated words here"
	localToken = "local-token-local-token-local-token"
)

type site struct {
	*Hub
	t    *testing.T
	web  *httptest.Server
	hub  *httptest.Server // for agents
	key  []byte
	jar  map[string]string
	step int64
	db   string // as the owner of the database
}

func open(t *testing.T) *site {
	s, admin := storetest.New(t)
	box, err := secret.NewBox(strings.Repeat("k", 40))
	if err != nil {
		t.Fatal(err)
	}
	key := totp.NewSecret()
	if err := s.CreateAdmin(context.Background(), store.Admin{Username: "admin", PasswordHash: auth.HashPassword(pass), TOTPSecret: box.Seal(key, auth.TOTPPurpose)}); err != nil {
		t.Fatal(err)
	}
	h := New(config.Hub{Origin: origin, AgentURL: "wss://myvm-agent.example.com", LocalAgentToken: localToken, TrustedProxies: []string{"127.0.0.1"}}, s, box, slog.New(slog.DiscardHandler))
	x := &site{Hub: h, t: t, web: httptest.NewServer(h.Web()), hub: httptest.NewServer(h.agents.Handler()), key: key, jar: map[string]string{}, db: admin}
	t.Cleanup(x.hub.Close)
	t.Cleanup(x.web.Close)
	t.Cleanup(func() { close(h.closing) })
	return x
}

func (x *site) request(method, path, body string, change ...func(*http.Request)) *http.Response {
	x.t.Helper()
	req, err := http.NewRequest(method, x.web.URL+path, strings.NewReader(body))
	if err != nil {
		x.t.Fatal(err)
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("CF-Connecting-IP", "203.0.113.7")
	for k, v := range x.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	for _, c := range change {
		c(req)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		x.t.Fatal(err)
	}
	x.t.Cleanup(func() { res.Body.Close() })
	for _, c := range res.Cookies() {
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || !strings.HasPrefix(c.Name, "__Host-") {
			x.t.Errorf("weak cookie: %v", c)
		}
		if x.jar[c.Name] = c.Value; c.MaxAge < 0 {
			delete(x.jar, c.Name)
		}
	}
	return res
}

func (x *site) call(method, path, body string, change ...func(*http.Request)) (int, map[string]any) {
	x.t.Helper()
	res := x.request(method, path, body, change...)
	b, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return res.StatusCode, out
}

func (x *site) login() {
	x.t.Helper()
	if code, body := x.call("POST", "/api/login/password", `{"username":"admin","password":"`+pass+`"}`); code != 204 {
		x.t.Fatalf("password: %d %v", code, body)
	}
	if code, body := x.call("POST", "/api/login/code", `{"code":"`+totp.Code(x.key, totp.StepAt(time.Now()))+`"}`); code != 204 {
		x.t.Fatalf("code: %d %v", code, body)
	}
}

func TestEverythingButLoginNeedsASession(t *testing.T) {
	x := open(t)
	for _, r := range [][2]string{{"GET", "/api/live"}, {"GET", "/api/devices"}, {"DELETE", "/api/devices/x"}, {"POST", "/api/enrolments"}} {
		if code, body := x.call(r[0], r[1], "{}"); code != 401 || body["error"] != "out" {
			t.Errorf("%s %s = %d %v", r[0], r[1], code, body)
		}
	}
	if code, body := x.call("GET", "/api/session", ""); code != 200 || body["in"] != false {
		t.Errorf("%d %v", code, body)
	}
	x.login()
	if _, body := x.call("GET", "/api/session", ""); body["in"] != true {
		t.Errorf("after login: %v", body)
	}
	if code, _ := x.call("GET", "/api/devices", ""); code != 200 {
		t.Errorf("devices = %d", code)
	}
	x.call("POST", "/api/logout", "")
	if code, _ := x.call("GET", "/api/devices", ""); code != 401 {
		t.Errorf("devices after logout = %d", code)
	}
}

func TestOtherSitesCannotSendRequests(t *testing.T) {
	x := open(t)
	x.login()
	for _, o := range []string{"", "https://evil.example", "null", origin + ".evil.example", "http://myvm.example.com"} {
		code, body := x.call("POST", "/api/enrolments", `{"name":"vm-2"}`, func(r *http.Request) { r.Header.Set("Origin", o) })
		if code != 403 || body["error"] != "origin" {
			t.Errorf("origin %q: %d %v", o, code, body)
		}
	}
}

func TestBadInputIsRefusedWithoutUsingATry(t *testing.T) {
	x := open(t)
	for _, body := range []string{"", "{", `{"username":"admin"}`, `{"username":"","password":"x"}`, `[]`, `{"username":"a","password":"` + strings.Repeat("x", 70_000) + `"}`} {
		if code, _ := x.call("POST", "/api/login/password", body); code != 400 {
			t.Errorf("%.40q = %d", body, code)
		}
	}
	if _, body := x.call("POST", "/api/login/password", `{"username":"admin","password":"no"}`); body["left"] != float64(4) {
		t.Errorf("tries left = %v", body)
	}
}

func TestABlockIsShownAndUsesTheRealAddress(t *testing.T) {
	x := open(t)
	for range 5 {
		x.call("POST", "/api/login/password", `{"username":"admin","password":"no"}`)
	}
	code, body := x.call("GET", "/api/session", "")
	if until, _ := body["until"].(float64); code != 403 || body["error"] != "blocked" || time.Until(time.UnixMilli(int64(until))).Round(time.Minute) != 15*time.Minute {
		t.Errorf("%d %v", code, body)
	}
	other := func(r *http.Request) { r.Header.Set("CF-Connecting-IP", "203.0.113.8") }
	if code, _ := x.call("GET", "/api/session", "", other); code != 200 {
		t.Errorf("another visitor = %d", code)
	}
}

type event struct {
	name string
	data []byte
}

// stream reads a stream of events.
func (x *site) stream(path string) (next func() event, stop func()) {
	x.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	res := x.request("GET", path, "", func(r *http.Request) { *r = *r.WithContext(ctx) })
	if res.StatusCode != 200 {
		x.t.Fatalf("%s = %d", path, res.StatusCode)
	}
	events := make(chan event)
	go func() {
		defer close(events)
		var e event
		in := bufio.NewReader(res.Body)
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			if name, ok := strings.CutPrefix(line, "event: "); ok {
				e = event{name: strings.TrimSpace(name)}
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				e.data = []byte(data)
				select {
				case events <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return func() event {
		x.t.Helper()
		select {
		case e, ok := <-events:
			if !ok {
				x.t.Fatal("the stream ended")
			}
			return e
		case <-time.After(12 * time.Second):
			x.t.Fatal("no news")
			return event{}
		}
	}, cancel
}

// watchFleet keeps the list of VMs the way the page does.
func (x *site) watchFleet() (next func() []VMView, stop func()) {
	x.t.Helper()
	read, stop := x.stream("/api/live")
	var vms []VMView
	return func() []VMView {
		x.t.Helper()
		switch e := read(); e.name {
		case "fleet":
			var all struct{ VMs []VMView }
			if err := json.Unmarshal(e.data, &all); err != nil {
				x.t.Fatal(err)
			}
			vms = all.VMs
		case "vm":
			var v VMView
			if err := json.Unmarshal(e.data, &v); err != nil {
				x.t.Fatal(err)
			}
			i := slices.IndexFunc(vms, func(o VMView) bool { return o.ID == v.ID })
			if i < 0 {
				x.t.Fatalf("news about an unknown VM: %s", e.data)
			}
			vms[i] = v
		default:
			x.t.Fatalf("unexpected event %q", e.name)
		}
		return vms
	}, stop
}

func (x *site) agent(token, name, mode string) (*agent.Link, context.CancelFunc) {
	x.t.Helper()
	l, err := agent.NewLink(strings.Replace(x.hub.URL, "http", "ws", 1))
	if err != nil {
		x.t.Fatal(err)
	}
	l.Token, l.Name, l.Dir, l.Log = token, name, x.t.TempDir(), slog.New(slog.DiscardHandler)
	l.Hello = wire.Hello{Protocol: wire.Protocol, Mode: mode, Note: "Online shop"}
	l.BeatEvery, l.MinWait, l.RefusedWait = 200*time.Millisecond, 20*time.Millisecond, 200*time.Millisecond
	return l, x.run(l)
}

func (x *site) run(l *agent.Link) context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); l.Run(ctx) }()
	stop := func() { cancel(); <-done }
	x.t.Cleanup(stop)
	return stop
}

func (x *site) connected(name string) bool {
	vms, err := x.store.VMs(context.Background())
	if err != nil {
		x.t.Fatal(err)
	}
	x.agents.mu.Lock()
	defer x.agents.mu.Unlock()
	for _, v := range vms {
		if v.Name == name && x.agents.links[v.ID] != nil {
			return true
		}
	}
	return false
}

func (x *site) await(what string, ok func() bool) {
	x.t.Helper()
	for range 400 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	x.t.Fatal("never happened: " + what)
}

func TestAddingAVMFromThePage(t *testing.T) {
	x := open(t)
	x.login()
	next, stop := x.watchFleet()
	defer stop()
	if f := next(); len(f) != 0 {
		t.Fatalf("fleet = %+v", f)
	}
	for _, bad := range []string{"", "VM 2", "-a", "a_b", strings.Repeat("a", 41), "../x"} {
		if code, _ := x.call("POST", "/api/enrolments", `{"name":"`+bad+`"}`); code != 400 {
			t.Errorf("name %q = %d", bad, code)
		}
	}
	code, body := x.call("POST", "/api/enrolments", `{"name":"vm-2"}`)
	if code != 200 || body["hub"] != "wss://myvm-agent.example.com" {
		t.Fatalf("%d %v", code, body)
	}
	l, _ := x.agent(body["token"].(string), "ignored", "control")
	for {
		if f := next(); len(f) == 1 && f[0].Ceiling == "control" {
			if v := f[0]; v.Name != "vm-2" || v.Link != "live" || v.Note != "Online shop" || v.IsHub {
				t.Errorf("%+v", v)
			}
			break
		}
	}
	if info, err := os.Stat(filepath.Join(l.Dir, "credential")); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("credential file: %v %v", info.Mode(), err)
	}
	if code, body := x.call("POST", "/api/enrolments", `{"name":"vm-2"}`); code != 409 || body["error"] != "taken" {
		t.Errorf("same name again: %d %v", code, body)
	}
	if second, _ := x.agent(body["token"].(string), "", "monitor"); second != nil {
		time.Sleep(300 * time.Millisecond)
		if vms, _ := x.store.VMs(context.Background()); len(vms) != 1 {
			t.Errorf("a used token added a VM: %+v", vms)
		}
	}
}

func TestTheHubVMRegistersItselfAndSurvivesLostFiles(t *testing.T) {
	x := open(t)
	_, stop := x.agent(localToken, "vm-1", "monitor")
	x.await("first connection", func() bool { return x.connected("vm-1") })
	stop()
	x.await("disconnect", func() bool { return !x.connected("vm-1") })
	x.agent(localToken, "vm-1", "monitor") // a new, empty folder
	x.await("connection after losing the files", func() bool { return x.connected("vm-1") })
	if vms, _ := x.store.VMs(context.Background()); len(vms) != 1 || !vms[0].IsHub {
		t.Errorf("%+v", vms)
	}
}

func TestAnAgentComesBackAfterACutConnection(t *testing.T) {
	x := open(t)
	x.agent(localToken, "vm-1", "monitor")
	// The agent may be back before anyone sees that it was gone, so look for another link.
	var last *link
	another := func() bool {
		x.agents.mu.Lock()
		defer x.agents.mu.Unlock()
		for _, l := range x.agents.links {
			if l != last {
				last = l
				return true
			}
		}
		return false
	}
	x.await("connection", another)
	for range 3 {
		last.conn.CloseNow()
		x.await("a new connection after the cut", another)
	}
}

func TestARevokedAgentStaysOut(t *testing.T) {
	x := open(t)
	ctx := context.Background()
	if err := x.store.AllowEnrolment(ctx, secret.HashToken("once"), "vm-2", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	l, stop := x.agent("once", "", "monitor")
	x.await("connection", func() bool { return x.connected("vm-2") })
	if err := x.store.RevokeVM(ctx, "vm-2"); err != nil {
		t.Fatal(err)
	}
	stop()
	x.run(l)
	time.Sleep(500 * time.Millisecond)
	x.agents.mu.Lock()
	defer x.agents.mu.Unlock()
	if len(x.agents.links) != 0 {
		t.Error("a revoked agent connected")
	}
}

func TestAgentPortShowsNothingElse(t *testing.T) {
	x := open(t)
	for _, path := range []string{"/", "/login", "/api/session", "/api/live"} {
		res, err := http.Get(x.hub.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Errorf("%s = %d", path, res.StatusCode)
		}
	}
	for _, header := range []string{"", "Bearer ", "Bearer wrong"} {
		req, _ := http.NewRequest("GET", x.hub.URL+wire.ConnectPath, nil)
		req.Header.Set("Authorization", header)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 {
			t.Errorf("connect with %q = %d", header, res.StatusCode)
		}
	}
}

func TestLoggedOutLiveStreamsEnd(t *testing.T) {
	x := open(t)
	x.recheck = time.Second
	x.login()
	next, stop := x.stream("/api/live")
	defer stop()
	x.call("POST", "/api/logout", "")
	for next().name != "out" {
	}
}

const webID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// pretendVM is a real agent connection with invented measurements.
type pretendVM struct {
	*agent.Link
	news chan struct{}
	beat atomic.Pointer[wire.Beat]
	asks chan wire.Follow
}

func (x *site) pretend() *pretendVM {
	x.t.Helper()
	l, err := agent.NewLink(strings.Replace(x.hub.URL, "http", "ws", 1))
	if err != nil {
		x.t.Fatal(err)
	}
	p := &pretendVM{Link: l, news: make(chan struct{}, 1), asks: make(chan wire.Follow, 10)}
	l.Token, l.Name, l.Dir, l.Log = localToken, "vm-1", x.t.TempDir(), slog.New(slog.DiscardHandler)
	l.Hello = wire.Hello{Protocol: wire.Protocol, Mode: "monitor"}
	l.MinWait, l.RefusedWait = 20*time.Millisecond, 200*time.Millisecond
	l.Latest, l.News = p.beat.Load, p.news
	if l.Spool, err = agent.OpenSpool(filepath.Join(l.Dir, "records"), l.Log); err != nil {
		x.t.Fatal(err)
	}
	x.t.Cleanup(func() { l.Spool.Close() })
	l.Follow = func(ctx context.Context, f wire.Follow, send func(wire.Lines) error) {
		p.asks <- f
		_ = send(wire.Lines{ID: f.ID})
		_ = send(wire.Lines{ID: f.ID, Lines: []wire.Line{{Level: "info", Text: "hello"}}})
		<-ctx.Done()
		p.asks <- wire.Follow{ID: "stopped " + f.ID}
	}
	return p
}

func (p *pretendVM) show(containers ...wire.Container) {
	p.beat.Store(&wire.Beat{OS: "Debian 13", Cores: 2, CPUPct: 12.5, RAMUsedMB: 900, RAMTotalMB: 4000, DiskUsedMB: 10, DiskTotalMB: 100, Images: 4,
		Networks: []wire.Network{{Name: "shop", Driver: "bridge", Containers: 1}}, Containers: containers})
	p.news <- struct{}{}
}

func web(state string) wire.Container {
	return wire.Container{ID: webID, Name: "web", Image: "shop:1", State: state, CPUPct: 3, RAMMB: 40, Since: time.Now().UnixMilli(), Networks: []string{"shop"}}
}

func crash(key string, at time.Time) wire.Record {
	lines := []wire.Line{}
	for i := range 20 {
		lines = append(lines, wire.Line{At: at.UnixMilli(), Level: "error", Text: fmt.Sprint("line ", i)})
	}
	return wire.Record{Key: key, Stop: &wire.Stop{ContainerID: webID, Name: "web", Image: "shop:1", At: at.UnixMilli(), Reason: "crash", ExitCode: 3, Logs: lines}}
}

func TestAStoppedContainerIsExplainedAlsoAfterItIsRemoved(t *testing.T) {
	x := open(t)
	x.login()
	p := x.pretend()
	next, stop := x.watchFleet()
	defer stop()
	until := func(state string, ok func(ContainerView) bool) ContainerView {
		t.Helper()
		for {
			if f := next(); len(f) == 1 && len(f[0].Containers) == 1 {
				if c := f[0].Containers[0]; c.State == state && ok(c) {
					return c
				}
			}
		}
	}
	p.show(web("running"))
	leave := x.run(p.Link)
	anything := func(ContainerView) bool { return true }
	if c := until("running", anything); c.ID != "vm-1.web" || c.VMID != "vm-1" || c.RAMMB != 40 || c.Stop != nil {
		t.Errorf("%+v", c)
	}
	at := time.Now()
	p.Spool.Add(crash("one", at))
	p.show(web("exited"))
	c := until("exited", func(c ContainerView) bool { return c.Stop != nil })
	if c.Stop.Reason != "crash" || c.Stop.ExitCode != 3 || len(c.Stop.Tail) != 8 || c.Stop.Tail[7].Text != "line 19" {
		t.Errorf("%+v", c.Stop)
	}
	p.show()
	if c := until("removed", anything); c.Stop == nil || c.Stop.At != at.UnixMilli() {
		t.Errorf("%+v", c)
	}

	res := x.request("GET", "/api/vms/vm-1/containers/web/stops", "")
	var list []StopView
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil || len(list) != 1 {
		t.Fatalf("stops = %+v %v", list, err)
	}
	if _, body := x.call("GET", fmt.Sprint("/api/stops/", list[0].ID), ""); len(body["logs"].([]any)) != 20 {
		t.Errorf("%v", body)
	}
	if code, _ := x.call("GET", "/api/stops/999999", ""); code != 404 {
		t.Errorf("unknown stop = %d", code)
	}

	// The same facts after the hub restarts.
	leave()
	x.await("the VM to disconnect", func() bool { return !x.connected("vm-1") })
	x.agents.serving.Wait()
	vms, err := x.store.VMs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	again := NewAgents(x.store, "", func() {}, x.log)
	if err := again.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	v := again.view(vms[0])
	if v.RAMTotalMB != 4000 || len(v.Containers) == 0 || v.Containers[0].Stop == nil || len(v.Containers[0].Stop.Tail) != 8 || v.Containers[0].Stop.Tail[0].Text != "line 12" {
		t.Errorf("after a restart: %+v", v)
	}
}

func TestRecordsKeptDuringABreakArriveOnce(t *testing.T) {
	x := open(t)
	x.login()
	p := x.pretend()
	now := time.Now().Truncate(time.Minute)
	for i := range 90 {
		at := now.Add(-time.Duration(i+1) * time.Minute)
		if i >= 10 && i < 20 {
			continue // the agent was off
		}
		p.Spool.Add(wire.Record{Key: fmt.Sprint("m", i), Minute: &wire.Minute{At: at.UnixMilli(), CPU: float64(i), RAM: 50, Disk: 1}})
	}
	p.Spool.Add(crash("one", now))
	p.Spool.Add(wire.Record{Key: "nonsense", Stop: &wire.Stop{Reason: "magic"}})
	stop := x.run(p.Link)
	empty := func() bool { list, _ := p.Spool.Next(map[string]bool{}, 1); return len(list) == 0 }
	x.await("all records confirmed", empty)
	stop()
	p.Spool.Add(crash("one", now)) // the confirmation got lost, so the agent sends it again
	p.Spool.Add(wire.Record{Key: "m5", Minute: &wire.Minute{At: now.Add(-6 * time.Minute).UnixMilli(), CPU: 99}})
	x.run(p.Link)
	x.await("repeated records confirmed", empty)

	res := x.request("GET", "/api/vms/vm-1/containers/web/stops", "")
	var list []StopView
	if json.NewDecoder(res.Body).Decode(&list); len(list) != 1 {
		t.Errorf("%d stops, want 1", len(list))
	}
	var use struct{ CPU, RAM []wire.Point }
	if err := json.NewDecoder(x.request("GET", "/api/vms/vm-1/usage?range=1h", "").Body).Decode(&use); err != nil {
		t.Fatal(err)
	}
	if n := len(use.CPU); n != 60 {
		t.Fatalf("%d points", n)
	}
	for i, p := range use.CPU {
		age := 59 - i
		if gone := age >= 10 && age < 20; gone != (p.V == nil) || p.V != nil && *p.V != float64(age) {
			t.Errorf("%d minutes ago: %+v", age, p)
		}
	}
	for _, r := range []string{"24h", "7d"} {
		if code, _ := x.call("GET", "/api/vms/vm-1/usage?range="+r, ""); code != 200 {
			t.Errorf("%s = %d", r, code)
		}
	}
	if code, _ := x.call("GET", "/api/vms/vm-1/usage?range=1y", ""); code != 400 {
		t.Errorf("unknown range = %d", code)
	}
	if code, _ := x.call("GET", "/api/vms/vm-9/usage?range=1h", ""); code != 404 {
		t.Errorf("unknown VM = %d", code)
	}
}

func TestTheLogIsFollowedOnlyWhileThePageIsOpen(t *testing.T) {
	x := open(t)
	x.login()
	if code, _ := x.call("GET", "/api/vms/vm-1/containers/web/log", ""); code != 404 {
		t.Errorf("log of an unknown VM = %d", code)
	}
	p := x.pretend()
	p.show(web("running"))
	stop := x.run(p.Link)
	x.await("the container", func() bool {
		x.agents.mu.Lock()
		defer x.agents.mu.Unlock()
		return len(x.agents.beats) == 1
	})
	next, leave := x.stream("/api/vms/vm-1/containers/web/log")
	ask := <-p.asks
	if ask.Container != webID || ask.Tail != 200 {
		t.Errorf("%+v", ask)
	}
	if e := next(); e.name != "lines" {
		t.Errorf("nothing said that the log is open: %+v", e)
	}
	if e := next(); e.name != "lines" || !strings.Contains(string(e.data), "hello") {
		t.Errorf("%s %s", e.name, e.data)
	}
	leave()
	select {
	case end := <-p.asks:
		if end.ID != "stopped "+ask.ID {
			t.Errorf("%+v", end)
		}
	case <-time.After(5 * time.Second):
		t.Error("the agent still reads the log after the page was closed")
	}
	if !x.connected("vm-1") {
		t.Error("closing a page disconnected the agent")
	}

	next, leave = x.stream("/api/vms/vm-1/containers/web/log")
	defer leave()
	<-p.asks
	next()
	next()
	stop()
	if e := next(); e.name != "end" {
		t.Errorf("after the agent left: %s", e.name)
	}
	if code, _ := x.call("GET", "/api/vms/vm-1/containers/web/log", ""); code != 409 {
		t.Errorf("log of a disconnected VM = %d", code)
	}
}

func TestSettingsAndAlertsOnThePage(t *testing.T) {
	x := open(t)
	for _, r := range [][2]string{{"GET", "/api/alerts"}, {"GET", "/api/settings"}, {"PUT", "/api/settings"}, {"POST", "/api/settings/test"},
		{"POST", "/api/settings/chats"}, {"PUT", "/api/settings/heartbeat"}, {"PUT", "/api/settings/log-days"}} {
		if code, _ := x.call(r[0], r[1], "{}"); code != 401 {
			t.Errorf("%s %s without a login = %d", r[0], r[1], code)
		}
	}
	x.login()
	const token = "123456789:AAsampleonlysampleonlysampleonlysample"
	good := `{"lang":"id","telegramOn":false,"telegramToken":"` + token + `","telegramChat":"42","webhookOn":false,"webhookUrl":"","limitDisk":80,"limitRam":90,"limitCpu":95}`
	if code, body := x.call("PUT", "/api/settings", good); code != 204 {
		t.Fatalf("%d %v", code, body)
	}
	if code, body := x.call("PUT", "/api/settings", strings.Replace(good, `"webhookUrl":""`, `"webhookUrl":"https://127.0.0.1/x"`, 1)); code != 400 || body["error"] != "field" || body["field"] != "webhookUrl" {
		t.Errorf("%d %v", code, body)
	}
	if code, body := x.call("PUT", "/api/settings/heartbeat", `{"url":"https://10.0.0.1/x"}`); code != 400 || body["field"] != "heartbeatUrl" {
		t.Errorf("%d %v", code, body)
	}
	for body, want := range map[string]int{`{"days":14}`: 204, `{"days":1000}`: 400, `{}`: 400} {
		if code, _ := x.call("PUT", "/api/settings/log-days", body); code != want {
			t.Errorf("%s = %d", body, code)
		}
	}
	if kept := x.agents.logsKept(); kept != 14*24*time.Hour {
		t.Errorf("logs are kept for %v", kept)
	}
	res := x.request("GET", "/api/settings", "")
	raw, _ := io.ReadAll(res.Body)
	var v map[string]any
	if json.Unmarshal(raw, &v); v["telegramSaved"] != true || v["limitDisk"] != float64(80) || v["logDays"] != float64(14) || v["lang"] != "id" || strings.Contains(string(raw), "AAsample") {
		t.Errorf("%s", raw)
	}
	entries, err := x.store.Audit(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	var changes []string
	for _, e := range entries {
		if strings.HasPrefix(e.Action, "change-") {
			changes = append(changes, e.Action+" "+e.IP)
		}
	}
	if !slices.Equal(changes, []string{"change-logs 203.0.113.7", "change-alerts 203.0.113.7"}) {
		t.Errorf("audit: %q", changes)
	}

	// A crash becomes an alert, and the open page is told about it.
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); x.engine.Run(ctx, x.changes.wait) }()
	defer func() { cancel(); <-ended }()
	read, stop := x.stream("/api/live")
	defer stop()
	p := x.pretend()
	p.show(web("running"))
	x.run(p.Link)
	x.await("the VM to connect", func() bool { return x.connected("vm-1") })
	p.Spool.Add(crash("one", time.Now()))
	p.show(web("exited"))
	x.await("an alert", func() bool {
		select {
		case p.news <- struct{}{}:
		default:
		}
		list, err := x.store.Alerts(context.Background(), 5)
		return err == nil && len(list) == 1
	})
	for {
		if e := read(); e.name == "alerts" {
			break
		}
	}
	var list []map[string]any
	if err := json.NewDecoder(x.request("GET", "/api/alerts", "").Body).Decode(&list); err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	if a := list[0]; a["kind"] != "container-stopped" || a["vmId"] != "vm-1" || a["containerId"] != "vm-1.web" || a["reason"] != "crash" || a["value"] != float64(3) || a["resolvedAt"] != nil {
		t.Errorf("%v", a)
	}
}

func TestMetricsNeedTheirToken(t *testing.T) {
	x := open(t)
	if res := x.request("GET", "/metrics", ""); res.StatusCode != 404 {
		t.Errorf("without a token in the settings = %d", res.StatusCode)
	}
	x.cfg.MetricsToken = strings.Repeat("m", 32)
	web2 := httptest.NewServer(x.Web())
	defer web2.Close()
	x.web = web2
	for _, given := range []string{"", "Bearer ", "Bearer wrong"} {
		if res := x.request("GET", "/metrics", "", func(r *http.Request) { r.Header.Set("Authorization", given) }); res.StatusCode != 401 {
			t.Errorf("%q = %d", given, res.StatusCode)
		}
	}
	p := x.pretend()
	odd := web("running")
	odd.Name = "we" + `"b`
	p.show(odd)
	x.run(p.Link)
	var body string
	x.await("numbers", func() bool {
		b, _ := io.ReadAll(x.request("GET", "/metrics", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+x.cfg.MetricsToken) }).Body)
		body = string(b)
		return strings.Contains(body, "myvm_vm_cpu_percent")
	})
	for _, want := range []string{"myvm_vm_up{vm=\"vm-1\"} 1\n", "myvm_vm_cpu_percent{vm=\"vm-1\"} 12.5\n", "myvm_vm_memory_used_bytes{vm=\"vm-1\"} 943718400\n", "# TYPE myvm_vm_up gauge\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in\n%s", want, body)
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if strings.Count(strings.ReplaceAll(line, `\"`, ""), `"`)%2 != 0 {
			t.Errorf("a label is not escaped: %s", line)
		}
	}
}
