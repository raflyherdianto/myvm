//go:build db

package hub

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"myvm/internal/secret"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

// echo stands in for the SSH server of a VM: it repeats what it gets.
func echo(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	return l.Addr().String()
}

func (x *site) terminal(vm string, change ...func(http.Header)) (*websocket.Conn, *http.Response) {
	x.t.Helper()
	head := http.Header{"Origin": {origin}}
	for k, v := range x.jar {
		head.Add("Cookie", k+"="+v)
	}
	for _, c := range change {
		c(head)
	}
	conn, res, err := websocket.Dial(x.t.Context(), strings.Replace(x.web.URL, "http", "ws", 1)+"/api/vms/"+vm+"/terminal", &websocket.DialOptions{HTTPHeader: head})
	if err != nil {
		return nil, res
	}
	x.t.Cleanup(func() { conn.CloseNow() })
	return conn, res
}

func (x *site) says(conn *websocket.Conn, text string) {
	x.t.Helper()
	ctx, cancel := context.WithTimeout(x.t.Context(), 5*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageBinary, []byte(text)); err != nil {
		x.t.Fatal(err)
	}
	if _, b, err := conn.Read(ctx); err != nil || string(b) != text {
		x.t.Fatalf("got %.40q %v", b, err)
	}
}

// ended waits for the end of a terminal and returns the reason that the page sees.
func (x *site) ended(conn *websocket.Conn) string {
	x.t.Helper()
	ctx, cancel := context.WithTimeout(x.t.Context(), 8*time.Second)
	defer cancel()
	_, _, err := conn.Read(ctx)
	var closed websocket.CloseError
	if !errors.As(err, &closed) {
		x.t.Fatalf("no reason: %v", err)
	}
	return closed.Reason
}

func (x *site) unlockFor(mode, vm string, key []byte) {
	x.t.Helper()
	code := totp.Code(key, totp.StepAt(time.Now()))
	if status, body := x.call("POST", "/api/vms/"+vm+"/access", `{"mode":"`+mode+`","code":"`+code+`"}`); status != 200 {
		x.t.Fatal(status, body)
	}
}

func TestATerminalReachesTheVMUntilItIsLocked(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	x.guarded("vm-2", "terminal", withKey(key))
	conn, _ := x.terminal("vm-2")
	if why := x.ended(conn); why != "locked" {
		t.Errorf("without access: %q", why)
	}
	x.unlockFor("terminal", "vm-2", key)
	conn, _ = x.terminal("vm-2")
	x.says(conn, "hello")
	conn.SetReadLimit(wire.MaxRelay)
	x.says(conn, strings.Repeat("x", 30_000))
	second, _ := x.terminal("vm-2")
	x.says(second, "a second window")
	second.Close(websocket.StatusNormalClosure, "")
	x.says(conn, "still here")
	x.call("DELETE", "/api/vms/vm-2/access", "")
	if why := x.ended(conn); why != "locked" {
		t.Errorf("after locking: %q", why)
	}
	x.agents.mu.Lock()
	defer x.agents.mu.Unlock()
	if len(x.agents.calls) != 0 {
		t.Error("the hub still waits for a terminal that is over")
	}
}

func TestControlIsNotEnoughForATerminal(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	x.guarded("vm-2", "terminal", withKey(key))
	x.unlockFor("control", "vm-2", key)
	conn, _ := x.terminal("vm-2")
	if why := x.ended(conn); why != "locked" {
		t.Errorf("%q", why)
	}
	low := totp.NewSecret()
	x.guarded("vm-3", "control", withKey(low))
	x.unlockFor("control", "vm-3", low)
	conn, _ = x.terminal("vm-3")
	if why := x.ended(conn); why != "mode" {
		t.Errorf("above the ceiling: %q", why)
	}
}

func TestATerminalNeedsThisPageAndALogin(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	x.guarded("vm-2", "terminal", withKey(key))
	x.unlockFor("terminal", "vm-2", key)
	for _, from := range []string{"", "null", "https://evil.example"} {
		if conn, res := x.terminal("vm-2", func(h http.Header) { h.Set("Origin", from) }); conn != nil || res.StatusCode != 403 {
			t.Errorf("origin %q was accepted", from)
		}
	}
	if conn, res := x.terminal("vm-9"); conn != nil || res.StatusCode != 404 {
		t.Error("a VM that does not exist was accepted")
	}
	x.recheck = 100 * time.Millisecond
	conn, _ := x.terminal("vm-2")
	x.says(conn, "hello")
	if err := x.store.CloseSession(t.Context(), secret.HashToken(x.jar[sessionCookie])); err != nil {
		t.Fatal(err)
	}
	if why := x.ended(conn); why != "out" {
		t.Errorf("after the login ended: %q", why)
	}
	if conn, res := x.terminal("vm-2"); conn != nil || res.StatusCode != 401 {
		t.Error("a terminal opened without a login")
	}
}

func TestLoggingOutEndsTheTerminal(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	x.guarded("vm-2", "terminal", withKey(key))
	x.unlockFor("terminal", "vm-2", key)
	conn, _ := x.terminal("vm-2")
	x.says(conn, "hello")
	x.call("POST", "/api/logout", "")
	if why := x.ended(conn); why != "locked" {
		t.Errorf("%q", why)
	}
}

// Another VM may not step in between, even when it learned the number of the terminal.
func TestOnlyTheVMThatWasAskedCanAnswer(t *testing.T) {
	x := open(t)
	ctx := context.Background()
	credentials := map[string]string{"vm-2": secret.NewToken(), "vm-3": secret.NewToken()}
	for name, credential := range credentials {
		once := secret.NewToken()
		if err := x.store.AllowEnrolment(ctx, secret.HashToken(once), name, time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		if _, err := x.store.Enrol(ctx, secret.HashToken(once), secret.HashToken(credential), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	c := &call{vm: x.vmID("vm-2"), agent: make(chan *websocket.Conn, 1), over: make(chan struct{})}
	x.agents.calls["number"] = c
	defer close(c.over)
	bring := func(credential, id string) int {
		conn, res, err := websocket.Dial(t.Context(), strings.Replace(x.hub.URL, "http", "ws", 1)+wire.RelayPath, &websocket.DialOptions{
			HTTPHeader: http.Header{"Authorization": {"Bearer " + credential}, wire.RelayHeader: {id}},
		})
		if err == nil {
			t.Cleanup(func() { conn.CloseNow() })
		}
		return res.StatusCode
	}
	if got := bring("made up", "number"); got != 401 {
		t.Errorf("without a credential: %d", got)
	}
	if got := bring(credentials["vm-3"], "number"); got != 404 {
		t.Errorf("another VM: %d", got)
	}
	if got := bring(credentials["vm-2"], "wrong"); got != 404 {
		t.Errorf("a wrong number: %d", got)
	}
	if got := bring(credentials["vm-2"], "number"); got != 101 {
		t.Errorf("the VM itself: %d", got)
	}
	if got := bring(credentials["vm-2"], "number"); got != 404 {
		t.Errorf("a second time: %d", got)
	}
}

func (x *site) vmID(name string) string {
	x.t.Helper()
	vms, err := x.store.VMs(context.Background())
	if err != nil {
		x.t.Fatal(err)
	}
	for _, v := range vms {
		if v.Name == name {
			return v.ID
		}
	}
	x.t.Fatal("no such VM: " + name)
	return ""
}
