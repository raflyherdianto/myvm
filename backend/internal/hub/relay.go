package hub

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"myvm/internal/secret"
	"myvm/internal/wire"
)

// call is a terminal in a browser that waits for the agent to bring the other end.
type call struct {
	vm    string // id
	agent chan *websocket.Conn
	over  chan struct{}
}

// relay takes the second connection of an agent. Only the VM that was asked can answer.
func (a *Agents) relay(w http.ResponseWriter, r *http.Request) {
	vm, _, ok := a.whose(w, r)
	if !ok {
		return
	}
	id := r.Header.Get(wire.RelayHeader)
	a.mu.Lock()
	waiting := a.calls[id]
	if waiting != nil && waiting.vm == vm.ID {
		delete(a.calls, id)
	} else {
		waiting = nil
	}
	a.mu.Unlock()
	if waiting == nil {
		http.Error(w, "nobody waits for this terminal", http.StatusNotFound)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	a.serving.Add(1)
	defer a.serving.Done()
	defer conn.CloseNow()
	conn.SetReadLimit(wire.MaxRelay)
	select {
	case waiting.agent <- conn:
		<-waiting.over
	case <-waiting.over:
	}
}

// join asks the agent for a terminal and passes everything on until one side ends it. It
// returns why it ended, or nothing when that was normal.
func (a *Agents) join(ctx context.Context, vmID, grant string, browser *websocket.Conn) string {
	id, c := secret.NewToken(), &call{vm: vmID, agent: make(chan *websocket.Conn), over: make(chan struct{})}
	a.mu.Lock()
	a.calls[id] = c
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.calls, id)
		a.mu.Unlock()
		close(c.over)
	}()
	within, cancel := context.WithTimeout(ctx, askWithin)
	defer cancel()
	type result struct {
		wire.Answer
		err error
	}
	answered := make(chan result, 1)
	go func() {
		got, err := a.Ask(within, vmID, wire.Ask{Do: "terminal", Grant: grant, Relay: id})
		answered <- result{got, err}
	}()
	for {
		select {
		case agent := <-c.agent:
			return splice(ctx, browser, agent)
		case r := <-answered:
			switch {
			case errors.Is(r.err, errNotConnected):
				return "offline"
			case r.err != nil:
				return "slow"
			case refusals[r.Why] != 0:
				return r.Why
			case r.Why != "":
				return "failed"
			}
			answered = nil // it said yes, so its connection is here or on its way
		case <-within.Done():
			return "slow"
		}
	}
}

// splice passes messages on both ways. A slow reader slows down the writer on the other side.
// It must not cancel ctx: that would cut the browser off before it hears the reason.
func splice(ctx context.Context, browser, agent *websocket.Conn) string {
	// pass returns nil when the receiver is gone. Reading from it tells why.
	pass := func(to, from *websocket.Conn) error {
		for {
			_, b, err := from.Read(ctx)
			if err != nil {
				return err
			}
			if to.Write(ctx, websocket.MessageBinary, b) != nil {
				return nil
			}
		}
	}
	left, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		if pass(agent, browser) != nil {
			close(left)
		}
	}()
	go func() { ended <- pass(browser, agent) }()
	ping := time.NewTicker(livePing) // Cloudflare closes a connection that is silent for 100 seconds
	defer ping.Stop()
	for {
		select {
		case <-left:
			agent.Close(websocket.StatusNormalClosure, "")
			return ""
		case err := <-ended:
			var closed websocket.CloseError
			switch {
			case errors.As(err, &closed) && closed.Reason == "locked":
				return "locked"
			case errors.As(err, &closed) && closed.Code == websocket.StatusNormalClosure:
				return ""
			}
			return "lost"
		case <-ping.C:
			go func() {
				within, stop := context.WithTimeout(ctx, 10*time.Second)
				defer stop()
				if browser.Ping(within) != nil {
					browser.CloseNow()
				} else if agent.Ping(within) != nil {
					agent.CloseNow()
				}
			}()
		}
	}
}

// terminal is a WebSocket for the page. The page cannot read the answer to a refused
// WebSocket, so every reason travels in the message that closes it.
func (h *Hub) terminal(c *gin.Context) {
	if c.GetHeader("Origin") != h.cfg.Origin { // guard lets every GET pass, but this one can do things
		refuse(c, http.StatusForbidden, "origin")
		return
	}
	v, ok := h.vm(c)
	if !ok {
		return
	}
	browser, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{InsecureSkipVerify: true}) // checked above
	if err != nil {
		return
	}
	defer browser.CloseNow()
	browser.SetReadLimit(wire.MaxRelay)
	ctx, cancel := context.WithTimeout(c.Request.Context(), longestGrant+time.Minute)
	defer cancel()
	why, grant := make(chan string, 1), h.grant(c, v.Name)
	go func() { why <- h.agents.join(ctx, v.ID, grant, browser) }()
	check := time.NewTicker(h.recheck)
	defer check.Stop()
	for {
		select {
		case reason := <-why:
			browser.Close(websocket.StatusNormalClosure, reason)
			return
		case <-check.C:
			if _, err := h.auth.Check(ctx, cookie(c, sessionCookie)); err != nil {
				browser.Close(websocket.StatusNormalClosure, "out")
				cancel()
				<-why
				return
			}
		case <-h.closing:
			browser.Close(websocket.StatusGoingAway, "lost")
			cancel()
			<-why
			return
		}
	}
}
