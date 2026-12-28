package hub

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"myvm/internal/store"
	"myvm/internal/wire"
)

const (
	liveEvery  = 10 * time.Second // look again even when nothing was reported
	liveAtMost = time.Second      // never faster than this

	// maxRemoved is how many removed containers are listed per VM. The ones with a problem
	// come first, so that a flood of short jobs does not hide a crash.
	maxRemoved = 30
)

// changes wakes everyone who waits for news.
type changes struct {
	mu   sync.Mutex
	next chan struct{}
}

func newChanges() *changes { return &changes{next: make(chan struct{})} }

func (c *changes) notify() {
	c.mu.Lock()
	defer c.mu.Unlock()
	close(c.next)
	c.next = make(chan struct{})
}

func (c *changes) wait() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.next
}

// The views are the shapes that the web app expects, see frontend/src/api/types.ts.

type VMView struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Note        string          `json:"note"`
	Tag         int             `json:"tag"`
	IsHub       bool            `json:"isHub"`
	Link        string          `json:"link"`
	LastSeen    int64           `json:"lastSeen"`
	Ceiling     string          `json:"ceiling"`
	HasKey      bool            `json:"hasKey"`
	DockerDown  bool            `json:"dockerDown"`
	Cores       int             `json:"cores"`
	OS          string          `json:"os"`
	CPUPct      float64         `json:"cpuPct"`
	RAMUsedMB   int64           `json:"ramUsedMb"`
	RAMTotalMB  int64           `json:"ramTotalMb"`
	DiskUsedMB  int64           `json:"diskUsedMb"`
	DiskTotalMB int64           `json:"diskTotalMb"`
	Images      int             `json:"images"`
	Networks    []wire.Network  `json:"networks"`
	Containers  []ContainerView `json:"containers"`
}

type ContainerView struct {
	ID          string    `json:"id"`
	VMID        string    `json:"vmId"`
	Name        string    `json:"name"`
	Image       string    `json:"image"`
	State       string    `json:"state"`
	CPUPct      float64   `json:"cpuPct"`
	RAMMB       float64   `json:"ramMb"`
	RAMLimitMB  *int64    `json:"ramLimitMb"`
	Since       int64     `json:"since"`
	Networks    []string  `json:"networks"`
	ProtectedAs *string   `json:"protectedAs"`
	Stop        *StopView `json:"stop"`
}

// StopView is a stop. Tail holds the last log lines, enough for the overview.
type StopView struct {
	ID       int64       `json:"id"`
	At       int64       `json:"at"`
	Reason   string      `json:"reason"`
	ExitCode int         `json:"exitCode"`
	Tail     []wire.Line `json:"tail,omitempty"`
}

func viewStop(s store.Stop, tail []wire.Line) *StopView {
	return &StopView{ID: s.ID, At: s.At.UnixMilli(), Reason: s.Reason, ExitCode: s.ExitCode, Tail: tail}
}

func isProblem(reason string) bool { return reason == "oom" || reason == "crash" }

func (h *Hub) fleet(ctx context.Context) ([]VMView, error) {
	vms, err := h.store.VMs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]VMView, 0, len(vms))
	for _, v := range vms {
		out = append(out, h.agents.view(v))
	}
	return out, nil
}

func (a *Agents) view(v store.VM) VMView {
	seen := a.LastSeen(v)
	out := VMView{
		ID: v.Name, Name: v.Name, Note: v.Note, Tag: v.Tag, IsHub: v.IsHub, Link: "live", LastSeen: seen.UnixMilli(), Ceiling: v.Ceiling,
		Networks: []wire.Network{}, Containers: []ContainerView{},
	}
	// Both times are equal until the agent says hello, and its mode is not known before that.
	if time.Since(seen) > OfflineAfter || seen.Equal(v.Created) {
		out.Link = "offline"
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	present := map[string]bool{}
	if b := a.beats[v.ID]; b != nil {
		out.HasKey, out.DockerDown, out.Cores, out.OS, out.CPUPct = b.HasKey, b.DockerDown, b.Cores, b.OS, b.CPUPct
		out.RAMUsedMB, out.RAMTotalMB, out.DiskUsedMB, out.DiskTotalMB = b.RAMUsedMB, b.RAMTotalMB, b.DiskUsedMB, b.DiskTotalMB
		out.Images, out.Networks = b.Images, b.Networks
		for _, c := range b.Containers {
			present[c.Name] = true
			w := ContainerView{
				ID: v.Name + "." + c.Name, VMID: v.Name, Name: c.Name, Image: c.Image, State: c.State,
				CPUPct: c.CPUPct, RAMMB: c.RAMMB, RAMLimitMB: c.RAMLimitMB, Since: c.Since, Networks: c.Networks,
			}
			if c.ProtectedAs != "" {
				w.ProtectedAs = &c.ProtectedAs
			}
			if s, ok := a.stops[v.ID][c.Name]; ok && s.ContainerID == c.ID && c.State != "running" && c.State != "created" {
				w.Stop = viewStop(s.Stop, s.tail)
			}
			if out.Link == "offline" || b.DockerDown {
				w.State = "unknown"
			}
			out.Containers = append(out.Containers, w)
		}
	}
	var removed []lastStop
	for name, s := range a.stops[v.ID] {
		if !present[name] && time.Since(s.At) < a.logLife {
			removed = append(removed, s)
		}
	}
	slices.SortFunc(removed, func(x, y lastStop) int {
		if p, q := isProblem(x.Reason), isProblem(y.Reason); p != q {
			if p {
				return -1
			}
			return 1
		}
		return cmp.Or(y.At.Compare(x.At), cmp.Compare(x.Name, y.Name))
	})
	for _, s := range removed[:min(len(removed), maxRemoved)] {
		out.Containers = append(out.Containers, ContainerView{
			ID: v.Name + "." + s.Name, VMID: v.Name, Name: s.Name, Image: s.Image, State: "removed",
			RAMLimitMB: s.RAMLimitMB, Since: s.At.UnixMilli(), Networks: []string{}, Stop: viewStop(s.Stop, s.tail),
		})
	}
	return out
}

// live sends all VMs once ("fleet"), and after that only the ones that changed ("vm"). It
// also tells when the list of alerts is different ("alerts").
func (h *Hub) live(c *gin.Context) {
	ctx := c.Request.Context()
	out := h.stream(c)
	defer out.close()
	look := time.NewTicker(liveEvery)
	defer look.Stop()
	var last map[string][]byte
	alerted := h.alerted.Load()
	for {
		changed := h.changes.wait()
		vms, err := h.fleet(ctx)
		if err != nil {
			if ctx.Err() == nil {
				h.log.Error("could not read the VMs", "error", err)
			}
			return
		}
		next, same := map[string][]byte{}, last != nil && len(vms) == len(last)
		for _, v := range vms {
			b, err := json.Marshal(v)
			if err != nil {
				h.log.Error("could not describe a VM", "vm", v.Name, "error", err)
				return
			}
			next[v.ID] = b
			same = same && last[v.ID] != nil
		}
		if !same {
			if !out.event("fleet", gin.H{"vms": vms, "now": time.Now().UnixMilli()}) {
				return
			}
		} else {
			for _, v := range vms {
				if !bytes.Equal(last[v.ID], next[v.ID]) && !out.event("vm", json.RawMessage(next[v.ID])) {
					return
				}
			}
		}
		last = next
		if n := h.alerted.Load(); n != alerted {
			if alerted = n; !out.event("alerts", struct{}{}) {
				return
			}
		}
		select {
		case <-time.After(liveAtMost):
		case <-ctx.Done():
			return
		}
	wait:
		for {
			select {
			case <-changed:
				break wait
			case <-look.C:
				break wait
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
}
