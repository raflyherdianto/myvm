//go:build js && wasm

// Command sshwasm is the SSH client of the terminal page. It runs in a worker of the browser,
// see frontend/src/ssh/worker.ts, which owns the connection and starts it with
//
//	sshOpen({user, key, passphrase, known, cols, rows}, {send, output, trust, ready, ended})
//
// and gets back {receive, lost, write, resize, shown, trusted}.
package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"sync"
	"syscall/js"
	"time"

	"myvm/internal/terminal"
)

func main() {
	js.Global().Set("sshOpen", js.FuncOf(func(_ js.Value, args []js.Value) any { return open(args[0], args[1]) }))
	select {}
}

func toGo(v js.Value) []byte {
	b := make([]byte, v.Get("length").Int())
	js.CopyBytesToGo(b, v)
	return b
}

func toJS(b []byte) js.Value {
	v := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(v, b)
	return v
}

func open(set, on js.Value) any {
	conn := &pipe{send: func(b []byte) { on.Call("send", toJS(b)) }}
	conn.more = sync.NewCond(&conn.mu)
	shown, trusted := make(chan struct{}, 1), make(chan bool, 1)
	typed := make(chan func(*terminal.Session), 1000)
	o := terminal.Options{
		User: set.Get("user").String(), Key: toGo(set.Get("key")), Passphrase: set.Get("passphrase").String(), Known: set.Get("known").String(),
		Cols: set.Get("cols").Int(), Rows: set.Get("rows").Int(),
		Trust: func(k string) bool { on.Call("trust", k); return <-trusted },
		Out:   func(b []byte) { on.Call("output", toJS(b)); <-shown },
	}
	go func() {
		s, err := terminal.Open(conn, o)
		clear(o.Key)
		if err == nil {
			on.Call("ready")
			go func() {
				for do := range typed {
					do(s)
				}
			}()
			err = s.Wait()
		}
		why, hostKey := "", ""
		var p *terminal.Problem
		if errors.As(err, &p) {
			why, hostKey = p.Why, p.HostKey
		}
		on.Call("ended", why, hostKey)
	}()
	// None of these may wait: the browser runs them on the thread that Go needs to go on.
	later := func(do func(*terminal.Session)) {
		select {
		case typed <- do:
		default:
		}
	}
	return js.ValueOf(map[string]any{
		"receive": js.FuncOf(func(_ js.Value, a []js.Value) any { conn.receive(toGo(a[0])); return nil }),
		"lost":    js.FuncOf(func(js.Value, []js.Value) any { conn.Close(); return nil }),
		"write": js.FuncOf(func(_ js.Value, a []js.Value) any {
			b := toGo(a[0])
			later(func(s *terminal.Session) { _ = s.Write(b) })
			return nil
		}),
		"resize": js.FuncOf(func(_ js.Value, a []js.Value) any {
			cols, rows := a[0].Int(), a[1].Int()
			later(func(s *terminal.Session) { _ = s.Resize(cols, rows) })
			return nil
		}),
		"shown":   js.FuncOf(func(js.Value, []js.Value) any { shown <- struct{}{}; return nil }),
		"trusted": js.FuncOf(func(js.Value, []js.Value) any { trusted <- true; return nil }),
	})
}

// pipe is a connection whose other end is a WebSocket in JavaScript.
type pipe struct {
	send   func([]byte)
	mu     sync.Mutex
	more   *sync.Cond
	buf    bytes.Buffer
	closed bool
}

func (p *pipe) receive(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.buf.Write(b)
	p.more.Signal()
}

func (p *pipe) Read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.buf.Len() == 0 {
		if p.closed {
			return 0, io.EOF
		}
		p.more.Wait()
	}
	return p.buf.Read(b)
}

func (p *pipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0, net.ErrClosed
	}
	p.send(b)
	return len(b), nil
}

func (p *pipe) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.more.Broadcast()
	return nil
}

type address struct{}

func (address) Network() string { return "websocket" }
func (address) String() string  { return "vm" }

func (*pipe) LocalAddr() net.Addr              { return address{} }
func (*pipe) RemoteAddr() net.Addr             { return address{} }
func (*pipe) SetDeadline(time.Time) error      { return nil }
func (*pipe) SetReadDeadline(time.Time) error  { return nil }
func (*pipe) SetWriteDeadline(time.Time) error { return nil }
