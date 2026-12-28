package agent

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/coder/websocket"
)

const maxTerminals = 5

// Relay joins a terminal in the browser to the SSH server of this VM. What passes through is
// encrypted by SSH between those two, so neither the hub nor the agent can read it. The
// address is a setting of this VM: nothing the hub says can point it anywhere else.
type Relay struct {
	Access *Access
	SSH    string                                                        // see SSHAddress
	Dial   func(ctx context.Context, id string) (*websocket.Conn, error) // to the hub
	Log    *slog.Logger

	recheck time.Duration
	open    chan struct{}
}

func NewRelay(access *Access, ssh string, dial func(context.Context, string) (*websocket.Conn, error), log *slog.Logger) *Relay {
	return &Relay{Access: access, SSH: ssh, Dial: dial, Log: log, recheck: time.Second, open: make(chan struct{}, maxTerminals)}
}

// Open connects both ends and returns. The terminal then lives until one end closes it or
// the grant ends. It does not end with ctx, because Cloudflare may cut the agent's main
// connection at any time.
func (r *Relay) Open(ctx context.Context, id, grant string) (err error) {
	if err := r.Access.Check(grant, "terminal"); err != nil {
		r.Log.Warn("refused", "do", "terminal", "reason", err)
		return err
	}
	select {
	case r.open <- struct{}{}:
	default:
		return &Denied{Why: "busy"}
	}
	defer func() {
		if err != nil {
			<-r.open
		}
	}()
	ctx = context.WithoutCancel(ctx)
	within, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	address, err := SSHAddress(r.SSH)
	if err != nil {
		return err
	}
	server, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(within, "tcp", address)
	if err != nil {
		r.Log.Warn("the SSH server does not answer", "address", address, "error", err)
		return &Denied{Why: "ssh"}
	}
	hub, err := r.Dial(within, id)
	if err != nil {
		server.Close()
		return fmt.Errorf("could not bring the terminal to the hub: %w", err)
	}
	r.Log.Info("terminal opened")
	go func() {
		defer func() { <-r.open }()
		r.carry(ctx, hub, server, grant)
		r.Log.Info("terminal closed")
	}()
	return nil
}

func (r *Relay) carry(ctx context.Context, hub *websocket.Conn, server net.Conn, grant string) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer server.Close()
	defer hub.CloseNow()
	ended := make(chan struct{}, 2)
	go func() {
		defer func() { ended <- struct{}{} }()
		buf := make([]byte, 32<<10)
		for {
			n, err := server.Read(buf)
			if n > 0 && hub.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
				return
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		defer func() { ended <- struct{}{} }()
		for {
			_, from, err := hub.Reader(ctx)
			if err != nil {
				return
			}
			if _, err := io.Copy(server, from); err != nil {
				return
			}
		}
	}()
	check, ping := time.NewTicker(r.recheck), time.NewTicker(25*time.Second)
	defer check.Stop()
	defer ping.Stop()
	for {
		select {
		case <-ended:
			hub.Close(websocket.StatusNormalClosure, "")
			return
		case <-check.C:
			if r.Access.Check(grant, "terminal") != nil {
				server.Close() // first, because the hub may take its time
				hub.Close(websocket.StatusPolicyViolation, "locked")
				return
			}
		case <-ping.C:
			go func() { // waiting for the answer may not delay the check above
				within, stop := context.WithTimeout(ctx, 10*time.Second)
				defer stop()
				if hub.Ping(within) != nil {
					cancel()
				}
			}()
		}
	}
}

// SSHAddress finds the VM as seen from inside the agent's container. The name "host" stands
// for the first address of the container's network, which is the VM itself: Docker gives
// every bridge network that gateway, also one without a way to the internet.
func SSHAddress(setting string) (string, error) {
	host, port, err := net.SplitHostPort(setting)
	if err != nil {
		return "", fmt.Errorf("MYVM_SSH must look like host:22: %w", err)
	}
	if host != "host" {
		return setting, nil
	}
	list, err := net.InterfaceAddrs()
	if err != nil {
		return "", err
	}
	for _, a := range list {
		if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() && p.Bits() < 31 {
			return net.JoinHostPort(first(p).String(), port), nil
		}
	}
	return "", errors.New("this container has no network, so it cannot reach the VM")
}

func first(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	binary.BigEndian.PutUint32(b[:], binary.BigEndian.Uint32(b[:])+1)
	return netip.AddrFrom4(b)
}
