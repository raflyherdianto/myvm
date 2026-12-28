package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"myvm/internal/wire"
)

// Link keeps the agent connected to the hub. The agent always calls the hub, so its VM
// needs no open port.
type Link struct {
	Hub   *url.URL
	Token string // one-time token, used only when there is no credential yet
	Name  string // only for the agent on the hub's own VM
	Hello wire.Hello
	Dir   string // where the credential is kept
	Log   *slog.Logger

	Latest func() *wire.Beat // the newest measurement, nil when there is none yet
	News   <-chan struct{}   // a value for every new measurement
	Spool  *Spool
	Follow func(ctx context.Context, f wire.Follow, send func(wire.Lines) error)
	Access *Access
	Answer func(ctx context.Context, a wire.Ask) wire.Answer

	BeatEvery, PingEvery time.Duration
	MinWait, MaxWait     time.Duration
	RefusedWait          time.Duration
}

// NewLink checks the address of the hub. An unencrypted connection is allowed only inside
// this computer or a Docker network.
func NewLink(hub string) (*Link, error) {
	u, err := url.Parse(hub)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") != "" || (u.Scheme != "wss" && u.Scheme != "ws") {
		return nil, errors.New("MYVM_HUB must look like wss://myvm-agent.example.com")
	}
	ip := net.ParseIP(u.Hostname())
	local := ip != nil && ip.IsLoopback() || ip == nil && !strings.Contains(u.Hostname(), ".")
	if u.Scheme == "ws" && !local {
		return nil, errors.New("MYVM_HUB must start with wss:// so that the connection is encrypted")
	}
	u.Path = ""
	return &Link{
		Hub: u, Log: slog.Default(),
		BeatEvery: 10 * time.Second, PingEvery: 25 * time.Second,
		MinWait: time.Second, MaxWait: time.Minute, RefusedWait: 5 * time.Minute,
	}, nil
}

var errRefused = errors.New("the hub does not accept this agent")

// Run connects and reconnects until ctx ends.
func (l *Link) Run(ctx context.Context) error {
	wait := l.MinWait
	for {
		began := time.Now()
		err := l.session(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(began) > l.MaxWait {
			wait = l.MinWait
		}
		pause := wait/2 + rand.N(wait/2+1) // spread out, so that many agents do not return at once
		if errors.Is(err, errRefused) {
			pause = l.RefusedWait
		}
		l.Log.Warn("not connected to the hub", "error", err, "retry", pause.Round(100*time.Millisecond))
		if !sleep(ctx, pause) {
			return ctx.Err()
		}
		wait = min(wait*2, l.MaxWait)
	}
}

func (l *Link) session(ctx context.Context) error {
	credential, err := l.credential()
	if err != nil {
		return err
	}
	if credential == "" {
		if credential, err = l.enrol(ctx); err != nil {
			return err
		}
	}
	err = l.connect(ctx, credential)
	if errors.Is(err, errRefused) && l.Token != "" {
		// The credential was revoked or the hub was installed again. A new token helps.
		if credential, err = l.enrol(ctx); err != nil {
			return err
		}
		err = l.connect(ctx, credential)
	}
	return err
}

// NameFile keeps the name of this VM, for the entry in the authenticator app.
const NameFile = "name"

func (l *Link) file() string { return filepath.Join(l.Dir, "credential") }

func (l *Link) credential() (string, error) {
	b, err := os.ReadFile(l.file())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return strings.TrimSpace(string(b)), err
}

// enrol trades the one-time token for a credential and keeps it.
func (l *Link) enrol(ctx context.Context) (string, error) {
	if l.Token == "" {
		return "", fmt.Errorf("%w: add this VM on the MyVM page to get a token", errRefused)
	}
	body, err := json.Marshal(wire.EnrolRequest{Token: l.Token, Name: l.Name})
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	u := *l.Hub
	u.Scheme, u.Path = strings.Replace(u.Scheme, "ws", "http", 1), wire.EnrolPath
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := direct.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return "", err
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusBadRequest:
		return "", fmt.Errorf("%w: %s", errRefused, bytes.TrimSpace(b))
	default:
		return "", fmt.Errorf("the hub answered %d", res.StatusCode)
	}
	var a wire.EnrolAnswer
	if err := json.Unmarshal(b, &a); err != nil || a.Credential == "" {
		return "", errors.New("unreadable answer from the hub")
	}
	if !wire.ValidName(a.Name) { // it is printed in the terminal of the owner later
		return "", errors.New("the hub sent a name that is not allowed")
	}
	_, err = os.Stat(l.file())
	first := errors.Is(err, os.ErrNotExist)
	if err := writeFile(filepath.Join(l.Dir, NameFile), a.Name); err != nil {
		return "", fmt.Errorf("could not keep the name: %w", err)
	}
	if err := writeFile(l.file(), a.Credential); err != nil {
		return "", fmt.Errorf("could not keep the credential: %w", err)
	}
	l.Log.Info("registered at the hub", "name", a.Name)
	// Only for a VM that is added on the page. The hub's own VM has no such page, and an
	// agent that enrols again may be talking to a hub that wants a new key for itself.
	if first && l.Name == "" && l.Access != nil {
		l.Access.Offer(l.Token)
	}
	return a.Credential, nil
}

// direct does not follow redirects, so that a credential never travels to another address.
var direct = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// writeFile replaces a private file in one step, so a power cut leaves the old or the new
// content and nothing in between.
func writeFile(path, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*") // created with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(text + "\n")
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (l *Link) connect(ctx context.Context, credential string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	u := *l.Hub
	u.Path = wire.ConnectPath
	dial, stop := context.WithTimeout(ctx, 30*time.Second)
	conn, res, err := websocket.Dial(dial, u.String(), &websocket.DialOptions{
		HTTPClient: direct, HTTPHeader: http.Header{"Authorization": {"Bearer " + credential}},
	})
	stop()
	if err != nil {
		if res != nil && res.StatusCode == http.StatusUnauthorized {
			return errRefused
		}
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(wire.MaxMessage)
	if err := l.send(ctx, conn, wire.Message{Hello: &l.Hello}); err != nil {
		return err
	}
	l.Log.Info("connected to the hub", "hub", l.Hub.Host)

	failed := make(chan error, 2)
	var tasks sync.WaitGroup
	defer tasks.Wait()
	defer cancel() // before waiting for the tasks
	tasks.Go(func() { failed <- l.listen(ctx, conn, &tasks) })
	tasks.Go(func() { failed <- l.deliver(ctx, conn) })
	if err := l.beat(ctx, conn); err != nil {
		return err
	}
	beat, ping := time.NewTicker(l.BeatEvery), time.NewTicker(l.PingEvery)
	defer beat.Stop()
	defer ping.Stop()
	for {
		select {
		case <-l.News:
			if err := l.beat(ctx, conn); err != nil {
				return err
			}
			beat.Reset(l.BeatEvery)
		case <-beat.C: // nothing new, but the hub should know that this VM is alive
			if err := l.beat(ctx, conn); err != nil {
				return err
			}
		case <-ping.C:
			// A dead connection can look open for minutes. The answer to a ping proves it is not.
			within, stop := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(within)
			stop()
			if err != nil {
				return fmt.Errorf("the hub does not answer: %w", err)
			}
		case err := <-failed:
			if websocket.CloseStatus(err) == websocket.StatusPolicyViolation {
				var closed websocket.CloseError
				errors.As(err, &closed)
				return fmt.Errorf("%w: %s", errRefused, closed.Reason)
			}
			return err
		case <-ctx.Done():
			conn.Close(websocket.StatusGoingAway, "agent stops")
			return ctx.Err()
		}
	}
}

// Relay opens a second connection to the hub, which carries one terminal.
func (l *Link) Relay(ctx context.Context, id string) (*websocket.Conn, error) {
	credential, err := l.credential()
	if err != nil {
		return nil, err
	}
	u := *l.Hub
	u.Path = wire.RelayPath
	conn, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		HTTPClient: direct, HTTPHeader: http.Header{"Authorization": {"Bearer " + credential}, wire.RelayHeader: {id}},
	})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(wire.MaxRelay)
	return conn, nil
}

func (l *Link) beat(ctx context.Context, conn *websocket.Conn) error {
	if l.Latest == nil {
		return nil
	}
	b := l.Latest()
	if b == nil {
		return nil
	}
	if l.Access != nil {
		with := *b
		with.HasKey = l.Access.HasKey()
		b = &with
	}
	return l.send(ctx, conn, wire.Message{Beat: b})
}

const (
	maxFollows = 10 // logs that can be watched at the same time
	maxActions = 10 // starts, stops, restarts and new terminals that can run at the same time
)

// listen handles what the hub sends.
func (l *Link) listen(ctx context.Context, conn *websocket.Conn, tasks *sync.WaitGroup) error {
	var mu sync.Mutex
	follows := map[string]context.CancelFunc{}
	actions := make(chan struct{}, maxActions)
	answer := func(ask wire.Ask, a wire.Answer) error {
		a.ID = ask.ID
		return l.send(ctx, conn, wire.Message{Answer: &a})
	}
	for {
		var m wire.Message
		if err := wsjson.Read(ctx, conn, &m); err != nil {
			return err
		}
		switch {
		case m.Ack != "" && l.Spool != nil:
			l.Spool.Done(m.Ack)
		case m.Follow != nil && l.Follow != nil:
			f := *m.Follow
			mu.Lock()
			busy := follows[f.ID] != nil || len(follows) >= maxFollows
			follow, stop := context.WithCancel(ctx)
			if !busy {
				follows[f.ID] = stop
			}
			mu.Unlock()
			send := func(lines wire.Lines) error { return l.send(ctx, conn, wire.Message{Lines: &lines}) }
			if busy {
				stop()
				if err := send(wire.Lines{ID: f.ID, Ended: true}); err != nil {
					return err
				}
				continue
			}
			tasks.Go(func() {
				defer func() {
					stop()
					mu.Lock()
					delete(follows, f.ID)
					mu.Unlock()
				}()
				l.Follow(follow, f, send)
			})
		case m.Ask != nil && l.Answer != nil:
			ask := *m.Ask
			// Everything about access is quick and never has to wait for a slow container.
			if !isAction(ask.Do) && ask.Do != "terminal" {
				if err := answer(ask, l.Answer(ctx, ask)); err != nil {
					return err
				}
				continue
			}
			select {
			case actions <- struct{}{}:
			default:
				if err := answer(ask, wire.Answer{Why: "busy"}); err != nil {
					return err
				}
				continue
			}
			tasks.Go(func() {
				defer func() { <-actions }()
				if err := answer(ask, l.Answer(ctx, ask)); err != nil && ctx.Err() == nil {
					l.Log.Warn("an answer did not reach the hub", "about", ask.Do, "error", err)
				}
			})
		case m.Unfollow != "":
			mu.Lock()
			if stop := follows[m.Unfollow]; stop != nil {
				stop()
			}
			mu.Unlock()
		}
	}
}

// deliver sends the records that the hub has not confirmed yet.
func (l *Link) deliver(ctx context.Context, conn *websocket.Conn) error {
	if l.Spool == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	const window = 20
	sent := map[string]bool{}
	for {
		waiting := l.Spool.unconfirmed(sent)
		if waiting < window {
			records, err := l.Spool.Next(sent, window-waiting)
			if err != nil {
				l.Log.Error("could not read a kept record", "error", err)
			}
			for _, r := range records {
				if err := l.send(ctx, conn, wire.Message{Record: &r}); err != nil {
					return err
				}
			}
		}
		select {
		case <-l.Spool.wake:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (l *Link) send(ctx context.Context, conn *websocket.Conn, m wire.Message) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, m)
}
