package agent

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// echo is a server that repeats every line. It stands in for the SSH server.
func echo(t *testing.T) (address string, accepted chan net.Conn) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	accepted = make(chan net.Conn, 20)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
			go io.Copy(c, c)
		}
	}()
	return l.Addr().String(), accepted
}

// hubSide is the end of the terminal at the hub.
func hubSide(t *testing.T) (dial func(context.Context, string) (*websocket.Conn, error), ends chan *websocket.Conn) {
	t.Helper()
	ends = make(chan *websocket.Conn, 20)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ends <- c
		<-r.Context().Done()
	}))
	t.Cleanup(s.Close)
	return func(ctx context.Context, _ string) (*websocket.Conn, error) {
		c, _, err := websocket.Dial(ctx, s.URL, nil)
		return c, err
	}, ends
}

func relay(t *testing.T, ceiling, mode string) (r *Relay, a *Access, grant string, servers chan net.Conn, ends chan *websocket.Conn) {
	t.Helper()
	vm := guard(t, ceiling)
	a, grant = vm.Access, vm.unlock(mode, vm.code(0))
	address, servers := echo(t)
	dial, ends := hubSide(t)
	r = NewRelay(a, address, dial, slog.New(slog.DiscardHandler))
	r.recheck = 10 * time.Millisecond
	return r, a, grant, servers, ends
}

func TestATerminalCarriesBothWaysUntilItIsLocked(t *testing.T) {
	r, a, grant, servers, ends := relay(t, "terminal", "terminal")
	ctx, cancel := context.WithCancel(t.Context())
	if err := r.Open(ctx, "id", grant); err != nil {
		t.Fatal(err)
	}
	cancel() // the main connection of the agent was cut
	hub, server := <-ends, <-servers
	if err := hub.Write(t.Context(), websocket.MessageBinary, []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	if _, b, err := hub.Read(t.Context()); err != nil || string(b) != "hello\n" {
		t.Fatalf("%q %v", b, err)
	}
	a.Lock(grant)
	_, _, err := hub.Read(t.Context())
	var closed websocket.CloseError
	if !errors.As(err, &closed) || closed.Reason != "locked" {
		t.Errorf("the hub heard %v", err)
	}
	server.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := bufio.NewReader(server).ReadString('\n'); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the connection to the SSH server is still open: %v", err)
	}
}

func TestATerminalEndsWithItsServer(t *testing.T) {
	r, _, grant, servers, ends := relay(t, "terminal", "terminal")
	if err := r.Open(t.Context(), "id", grant); err != nil {
		t.Fatal(err)
	}
	(<-servers).Close()
	if _, _, err := (<-ends).Read(t.Context()); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Errorf("%v", err)
	}
}

func TestNoTerminalWithoutTerminalAccess(t *testing.T) {
	r, _, control, servers, _ := relay(t, "terminal", "control")
	for name, grant := range map[string]string{"none": "", "made up": strings.Repeat("x", 43), "control only": control} {
		if got := why(r.Open(t.Context(), "id", grant)); got != "locked" {
			t.Errorf("%s: %s", name, got)
		}
	}
	low, _, grant, others, _ := relay(t, "control", "control")
	if got := why(low.Open(t.Context(), "id", grant)); got != "mode" {
		t.Errorf("above the ceiling: %s", got)
	}
	if len(servers)+len(others) != 0 {
		t.Error("the SSH server was reached without access")
	}
}

func TestTerminalsAreLimitedAndGiveTheirPlaceBack(t *testing.T) {
	r, _, grant, _, ends := relay(t, "terminal", "terminal")
	for range maxTerminals {
		if err := r.Open(t.Context(), "id", grant); err != nil {
			t.Fatal(err)
		}
	}
	var d *Denied
	if err := r.Open(t.Context(), "id", grant); !errors.As(err, &d) || d.Why != "busy" {
		t.Errorf("%v", err)
	}
	(<-ends).CloseNow()
	for range 200 {
		if err := r.Open(t.Context(), "id", grant); err == nil {
			r.SSH = "127.0.0.1:1"
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.SSH != "127.0.0.1:1" {
		t.Fatal("a closed terminal keeps its place")
	}
	(<-ends).CloseNow()
	for range 200 { // a server that does not answer may not cost a place either
		if err := r.Open(t.Context(), "id", grant); errors.As(err, &d) && d.Why == "ssh" && len(r.open) < maxTerminals {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("a failed terminal keeps its place")
}

func TestTheVMIsTheFirstAddressOfTheNetwork(t *testing.T) {
	for in, want := range map[string]string{"172.21.0.5/16": "172.21.0.1", "10.0.0.130/26": "10.0.0.129", "192.168.32.7/20": "192.168.32.1"} {
		if got := first(netip.MustParsePrefix(in)).String(); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if got, err := SSHAddress("10.1.2.3:2222"); err != nil || got != "10.1.2.3:2222" {
		t.Error(got, err)
	}
	if _, err := SSHAddress("host"); err == nil {
		t.Error("an address without a port was accepted")
	}
}
