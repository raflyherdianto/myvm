package hub

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"

	"myvm/internal/alert"
	"myvm/internal/store"
)

const endedAlerts = 50 // how many alerts that have ended are listed

var logDays = []int{3, 7, 14, 30}

// watched describes the VMs for the alert engine.
func (h *Hub) watched(ctx context.Context) ([]alert.VM, error) {
	vms, err := h.store.VMs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]alert.VM, 0, len(vms))
	for _, v := range vms {
		out = append(out, h.agents.watched(v))
	}
	return out, nil
}

func (a *Agents) watched(v store.VM) alert.VM {
	seen := a.LastSeen(v)
	out := alert.VM{ID: v.ID, Name: v.Name, Created: v.Created, LastSeen: seen, Offline: time.Since(seen) > OfflineAfter, Containers: map[string]alert.Container{}}
	a.mu.Lock()
	defer a.mu.Unlock()
	out.Heard = a.heard[v.ID]
	b := a.beats[v.ID]
	if b == nil {
		return out
	}
	out.DockerDown, out.CPU, out.RAM, out.Disk = b.DockerDown, b.CPUPct, share(b.RAMUsedMB, b.RAMTotalMB), share(b.DiskUsedMB, b.DiskTotalMB)
	for _, c := range b.Containers {
		w := alert.Container{State: c.State, Since: time.UnixMilli(c.Since)}
		if s, ok := a.stops[v.ID][c.Name]; ok && s.ContainerID == c.ID && c.State != "running" {
			w.Stop = &s.Stop
		}
		out.Containers[c.Name] = w
	}
	return out
}

func share(used, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(used) / float64(total) * 100
}

func (h *Hub) alerts(c *gin.Context) {
	list, err := h.store.Alerts(c.Request.Context(), endedAlerts)
	if err != nil {
		h.broken(c, err)
		return
	}
	out := make([]gin.H, 0, len(list))
	for _, a := range list {
		var container, resolved any
		if a.Kind == alert.Stopped {
			container = a.VM + "." + a.Subject
		}
		if a.ResolvedAt != nil {
			resolved = a.ResolvedAt.UnixMilli()
		}
		out = append(out, gin.H{
			"id": a.ID, "kind": a.Kind, "vmId": a.VM, "containerId": container, "subject": a.Subject, "reason": a.Reason, "value": a.Value,
			"note": a.Note, "at": a.At.UnixMilli(), "resolvedAt": resolved, "sentTo": a.SentTo, "failedTo": a.FailedTo,
		})
	}
	c.JSON(http.StatusOK, out)
}

func (h *Hub) settings(c *gin.Context) {
	v, err := h.engine.Show(c.Request.Context())
	if err != nil {
		h.broken(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}

// unusable answers when a setting cannot be used. It returns false when err is something else.
func unusable(c *gin.Context, err error) bool {
	var w *alert.Wrong
	if !errors.As(err, &w) {
		return false
	}
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "field", "field": w.Field})
	return true
}

// record writes what the admin did to the audit log.
func (h *Hub) record(c *gin.Context, action, subject string) {
	v := h.visitor(c)
	h.write(c, store.AuditEntry{Action: action, Subject: subject, Device: v.Label, IP: v.IP.String(), OK: true})
}

func (h *Hub) write(c *gin.Context, e store.AuditEntry) {
	ctx, cancel := finish(c, 5*time.Second)
	defer cancel()
	if err := h.store.Record(ctx, e); err != nil {
		h.log.Error("could not write to the audit log", "action", e.Action, "error", err)
	}
}

func (h *Hub) saveSettings(c *gin.Context) {
	var in alert.Choice
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	if err := h.engine.Save(c.Request.Context(), in); err != nil {
		if !unusable(c, err) {
			h.broken(c, err)
		}
		return
	}
	h.record(c, "change-alerts", "")
	c.Status(http.StatusNoContent)
}

func (h *Hub) trySettings(c *gin.Context) {
	var in alert.Choice
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	out, err := h.engine.Try(c.Request.Context(), in)
	if err != nil {
		if !unusable(c, err) {
			h.broken(c, err)
		}
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *Hub) chats(c *gin.Context) {
	var in struct {
		Token string `json:"token"`
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	out, err := h.engine.Chats(c.Request.Context(), in.Token)
	var f *alert.Failure
	switch {
	case err == nil:
		c.JSON(http.StatusOK, out)
	case errors.As(err, &f):
		refuse(c, http.StatusConflict, f.Why)
	case !unusable(c, err):
		h.broken(c, err)
	}
}

func (h *Hub) saveHeartbeat(c *gin.Context) {
	var in struct {
		URL string `json:"url"`
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	beat, err := h.engine.SetHeartbeat(c.Request.Context(), in.URL)
	if err != nil {
		if !unusable(c, err) {
			h.broken(c, err)
		}
		return
	}
	h.record(c, "change-heartbeat", "")
	c.JSON(http.StatusOK, beat)
}

func (h *Hub) saveLogDays(c *gin.Context) {
	var in struct {
		Days int `json:"days"`
	}
	if c.ShouldBindJSON(&in) != nil || !slices.Contains(logDays, in.Days) {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	err := h.store.ChangeSettings(c.Request.Context(), func(s *store.Settings) error { s.LogDays = in.Days; return nil })
	if err != nil {
		h.broken(c, err)
		return
	}
	h.agents.keepLogs(in.Days)
	h.changes.notify()
	h.record(c, "change-logs", "")
	c.Status(http.StatusNoContent)
}
