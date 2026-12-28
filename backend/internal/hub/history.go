package hub

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/wire"
)

// vm finds the VM in the address, or answers that it does not exist.
func (h *Hub) vm(c *gin.Context) (store.VM, bool) {
	vms, err := h.store.VMs(c.Request.Context())
	if err != nil {
		h.broken(c, err)
		return store.VM{}, false
	}
	for _, v := range vms {
		if v.Name == c.Param("vm") {
			return v, true
		}
	}
	refuse(c, http.StatusNotFound, "missing")
	return store.VM{}, false
}

func (h *Hub) stops(c *gin.Context) {
	v, ok := h.vm(c)
	if !ok {
		return
	}
	list, err := h.store.Stops(c.Request.Context(), v.ID, c.Param("name"), time.Now().Add(-h.agents.logsKept()))
	if err != nil {
		h.broken(c, err)
		return
	}
	out := make([]*StopView, 0, len(list))
	for _, s := range list {
		out = append(out, viewStop(s, nil))
	}
	c.JSON(http.StatusOK, out)
}

func (h *Hub) stopLog(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		refuse(c, http.StatusNotFound, "missing")
		return
	}
	logs, ram, logError, err := h.store.StopLog(c.Request.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		refuse(c, http.StatusNotFound, "missing")
		return
	} else if err != nil {
		h.broken(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"logs": logs, "ram": ram, "logError": logError})
}

var ranges = map[string]struct {
	step  time.Duration
	steps int
}{
	"1h":  {time.Minute, 60},
	"24h": {15 * time.Minute, 96},
	"7d":  {2 * time.Hour, 84},
	"90d": {12 * time.Hour, 180},
}

func (h *Hub) usage(c *gin.Context) {
	r, ok := ranges[c.Query("range")]
	if !ok {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	v, ok := h.vm(c)
	if !ok {
		return
	}
	// Steps end with the last full minute. Older data only exists per hour.
	end := time.Now().Truncate(time.Minute)
	if span := r.step * time.Duration(r.steps); span > store.KeepMinutes {
		end = end.Truncate(time.Hour).Add(time.Hour)
	}
	from := end.Add(-r.step * time.Duration(r.steps))
	use, err := h.store.Usage(c.Request.Context(), v.ID, from, r.step, r.steps)
	if err != nil {
		h.broken(c, err)
		return
	}
	cpu, ram := make([]wire.Point, r.steps), make([]wire.Point, r.steps)
	for i := range r.steps {
		// A point stands for the time up to it, so that the last one means "now".
		at := from.Add(r.step * time.Duration(i+1)).UnixMilli()
		cpu[i].T, ram[i].T = at, at
	}
	for _, u := range use {
		if u.Step >= 0 && u.Step < r.steps {
			cpu[u.Step].V, ram[u.Step].V = &u.CPU, &u.RAM
		}
	}
	if n := r.steps - 1; r.step == time.Minute && cpu[n].V == nil && time.Since(h.agents.LastSeen(v)) < silence {
		cpu, ram = cpu[:n], ram[:n] // that minute is still on its way
	}
	c.JSON(http.StatusOK, gin.H{"cpu": cpu, "ram": ram})
}

// followLog sends the log of a container while the page is open.
func (h *Hub) followLog(c *gin.Context) {
	v, ok := h.vm(c)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	lines, err := h.agents.Follow(ctx, v.ID, c.Param("name"))
	if err != nil {
		refuse(c, http.StatusConflict, "offline")
		return
	}
	out := h.stream(c)
	defer out.close()
	if !out.alive() {
		return
	}
	for {
		select {
		case l, open := <-lines:
			if !open {
				out.event("end", struct{}{})
				return
			}
			// The first batch may be empty: it says that the log is open.
			if (len(l.Lines) > 0 || l.Skipped > 0 || !l.Ended) && !out.event("lines", gin.H{"lines": l.Lines, "skipped": l.Skipped}) {
				return
			}
		case <-out.ping.C:
			if !out.alive() {
				return
			}
		case <-out.check.C:
			if !out.stillIn() {
				return
			}
		case <-ctx.Done():
			return
		case <-h.closing:
			return
		}
	}
}

var errNotConnected = errors.New("not connected")

// Follow asks an agent for the log of a container. The channel closes when the log ends or
// the agent disconnects.
func (a *Agents) Follow(ctx context.Context, vmID, name string) (<-chan wire.Lines, error) {
	a.mu.Lock()
	l, id := a.links[vmID], ""
	if b := a.beats[vmID]; b != nil {
		for _, c := range b.Containers {
			if c.Name == name {
				id = c.ID
			}
		}
	}
	a.mu.Unlock()
	if l == nil || id == "" {
		return nil, errNotConnected
	}
	f := &follow{lines: make(chan wire.Lines, 32)}
	key := secret.NewToken()
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil, errNotConnected
	}
	l.follows[key] = f
	l.mu.Unlock()
	context.AfterFunc(ctx, func() {
		if l.drop(key) {
			_ = l.send(context.Background(), wire.Message{Unfollow: key})
		}
	})
	// A write that is cancelled halfway breaks the connection, so it does not use ctx.
	if err := l.send(context.WithoutCancel(ctx), wire.Message{Follow: &wire.Follow{ID: key, Container: id, Tail: 200}}); err != nil {
		l.drop(key)
		return nil, err
	}
	return f.lines, nil
}

type follow struct {
	lines   chan wire.Lines
	skipped int
}

// drop ends a follow. It returns false when it had already ended.
func (l *link) drop(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.follows[key]
	if f == nil {
		return false
	}
	delete(l.follows, key)
	close(f.lines)
	return true
}

// lines passes log lines on. A page that reads too slowly misses some instead of blocking
// the agent.
func (l *link) lines(m *wire.Lines) {
	l.mu.Lock()
	f := l.follows[m.ID]
	if f != nil {
		m.Lines, m.Skipped = cleanLines(m.Lines), max(m.Skipped, 0)+f.skipped
		select {
		case f.lines <- *m:
			f.skipped = 0
		default:
			f.skipped = m.Skipped + len(m.Lines)
		}
	}
	l.mu.Unlock()
	if m.Ended {
		l.drop(m.ID)
	}
}
