package hub

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

// The hub only passes codes and grants on, and the agent decides. A grant lives in a cookie of
// the browser that opened access and is never stored here.

const (
	grantCookie  = "__Host-myvm-open-" // followed by the name of the VM
	longestGrant = 30 * time.Minute

	askWithin  = 15 * time.Second
	actWithin  = 90 * time.Second  // for the page: Cloudflare gives up after 100
	doneWithin = 170 * time.Second // for the audit log: longer than the agent waits for Docker
)

var (
	grantShape  = regexp.MustCompile(`^[A-Za-z0-9_-]{32,100}$`)
	secretShape = regexp.MustCompile(`^[A-Z2-7]{32}$`)

	errSlow = errors.New("the agent did not answer in time")
	errLost = errors.New("the connection ended before the agent answered")
)

// Ask sends a question to the agent of a VM and waits for the answer.
func (a *Agents) Ask(ctx context.Context, vmID string, ask wire.Ask) (wire.Answer, error) {
	a.mu.Lock()
	l := a.links[vmID]
	a.mu.Unlock()
	if l == nil {
		return wire.Answer{}, errNotConnected
	}
	ask.ID = secret.NewToken()
	answer := make(chan wire.Answer, 1)
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return wire.Answer{}, errNotConnected
	}
	l.asks[ask.ID] = answer
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		delete(l.asks, ask.ID)
		l.mu.Unlock()
	}()
	// A write that is cancelled halfway breaks the connection, so it does not use ctx.
	if err := l.send(context.WithoutCancel(ctx), wire.Message{Ask: &ask}); err != nil {
		return wire.Answer{}, errNotConnected
	}
	select {
	case got, ok := <-answer:
		if !ok {
			return wire.Answer{}, errLost
		}
		return got, nil
	case <-ctx.Done():
		return wire.Answer{}, errSlow
	}
}

func (l *link) answer(got *wire.Answer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if waiting := l.asks[got.ID]; waiting != nil {
		delete(l.asks, got.ID)
		waiting <- *got
	}
}

// containerID finds the container that has this name now.
func (a *Agents) containerID(vmID, name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if b := a.beats[vmID]; b != nil {
		for _, c := range b.Containers {
			if c.Name == name {
				return c.ID
			}
		}
	}
	return ""
}

var refusals = map[string]int{
	"wrong": http.StatusForbidden, "locked": http.StatusForbidden, "mode": http.StatusForbidden, "protected": http.StatusForbidden,
	"no-key": http.StatusConflict, "no-offer": http.StatusConflict, "docker": http.StatusConflict, "failed": http.StatusConflict,
	"ssh": http.StatusConflict, "gone": http.StatusNotFound, "blocked": http.StatusTooManyRequests, "busy": http.StatusTooManyRequests,
}

// passed reports whether the agent agreed. Otherwise it answers the page.
func passed(c *gin.Context, got wire.Answer, err error) bool {
	switch {
	case errors.Is(err, errSlow), errors.Is(err, errLost):
		refuse(c, http.StatusGatewayTimeout, "slow")
	case err != nil:
		refuse(c, http.StatusConflict, "offline")
	case got.Why == "":
		return true
	case refusals[got.Why] == 0:
		refuse(c, http.StatusConflict, "failed")
	default:
		body := gin.H{"error": got.Why, "left": min(max(got.Left, 0), 10)}
		if got.Why == "blocked" {
			body["until"] = time.Now().Add(time.Duration(min(max(got.Seconds, 0), 86400)) * time.Second).UnixMilli()
		}
		if got.Why == "docker" {
			body["detail"] = short(got.Detail, 300)
		}
		c.AbortWithStatusJSON(refusals[got.Why], body)
	}
	return false
}

// finish lasts as long as it has to, also when the page is closed. Otherwise closing it at
// the right moment would leave an action out of the audit log.
func finish(c *gin.Context, within time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(c.Request.Context()), within)
}

func (h *Hub) recordVM(c *gin.Context, vm store.VM, action, subject string, ok bool) {
	v := h.visitor(c)
	h.write(c, store.AuditEntry{Action: action, Subject: subject, VM: &vm.Name, Device: v.Label, IP: v.IP.String(), OK: ok})
}

func (h *Hub) newKey(c *gin.Context) {
	var in struct {
		Token string `json:"token" binding:"required,max=200"`
	}
	v, ok := h.vm(c)
	if !ok {
		return
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	ctx, cancel := finish(c, askWithin)
	defer cancel()
	got, err := h.agents.Ask(ctx, v.ID, wire.Ask{Do: "new-key", Token: in.Token})
	if !passed(c, got, err) {
		return
	}
	if !secretShape.MatchString(got.Secret) {
		refuse(c, http.StatusConflict, "failed")
		return
	}
	h.recordVM(c, v, "show-key", "", true)
	c.JSON(http.StatusOK, gin.H{"secret": got.Secret, "uri": totp.TextURI(got.Secret, v.Name)})
}

func (h *Hub) confirmKey(c *gin.Context) {
	var in struct {
		Token string `json:"token" binding:"required,max=200"`
		Code  string `json:"code" binding:"required,len=6,numeric"`
	}
	v, ok := h.vm(c)
	if !ok {
		return
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	ctx, cancel := finish(c, askWithin)
	defer cancel()
	if got, err := h.agents.Ask(ctx, v.ID, wire.Ask{Do: "confirm-key", Token: in.Token, Code: in.Code}); passed(c, got, err) {
		c.Status(http.StatusNoContent)
	}
}

func (h *Hub) unlock(c *gin.Context) {
	var in struct {
		Mode string `json:"mode" binding:"required,oneof=control terminal"`
		Code string `json:"code" binding:"required,len=6,numeric"`
	}
	v, ok := h.vm(c)
	if !ok {
		return
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	ctx, cancel := finish(c, askWithin)
	defer cancel()
	got, err := h.agents.Ask(ctx, v.ID, wire.Ask{Do: "unlock", Mode: in.Mode, Code: in.Code, Grant: h.grant(c, v.Name)})
	if err == nil && (got.Why == "wrong" || got.Why == "blocked") {
		h.recordVM(c, v, "code-failed", "", false)
	}
	if !passed(c, got, err) {
		return
	}
	life := min(time.Duration(got.Seconds)*time.Second, longestGrant)
	if !grantShape.MatchString(got.Grant) || life <= 0 {
		refuse(c, http.StatusConflict, "failed")
		return
	}
	h.recordVM(c, v, "open-"+in.Mode, "", true)
	until := time.Now().Add(life).UnixMilli()
	setCookie(c, grantCookie+v.Name, in.Mode+"."+strconv.FormatInt(until, 10)+"."+got.Grant, life)
	c.JSON(http.StatusOK, gin.H{"until": until})
}

type loan struct {
	VM    string `json:"vm"`
	Mode  string `json:"mode"`
	Until int64  `json:"until"`
	grant string
}

// loans reads what this browser has open. The agent has the last word on every use.
func loans(c *gin.Context) []loan {
	out := []loan{}
	for _, k := range c.Request.Cookies() {
		name, ok := strings.CutPrefix(k.Name, grantCookie)
		if !ok || !wire.ValidName(name) {
			continue
		}
		parts := strings.SplitN(k.Value, ".", 3)
		if len(parts) != 3 || !slices.Contains([]string{"control", "terminal"}, parts[0]) || !grantShape.MatchString(parts[2]) {
			continue
		}
		until, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || until <= time.Now().UnixMilli() {
			continue
		}
		out = append(out, loan{VM: name, Mode: parts[0], Until: until, grant: parts[2]})
	}
	return out
}

func (h *Hub) grant(c *gin.Context, vm string) string {
	for _, l := range loans(c) {
		if l.VM == vm {
			return l.grant
		}
	}
	return ""
}

func (h *Hub) access(c *gin.Context) { c.JSON(http.StatusOK, loans(c)) }

// lock always works for the page: without the cookie nobody can use the grant any more, also
// when the agent is away and hears nothing of it.
func (h *Hub) lock(c *gin.Context) {
	v, ok := h.vm(c)
	if !ok {
		return
	}
	if grant := h.grant(c, v.Name); grant != "" {
		ctx, cancel := finish(c, 5*time.Second)
		defer cancel()
		if _, err := h.agents.Ask(ctx, v.ID, wire.Ask{Do: "lock", Grant: grant}); err != nil {
			h.log.Warn("the agent did not hear that access was locked", "vm", v.Name, "error", err)
		}
		h.recordVM(c, v, "lock", "", true)
	}
	setCookie(c, grantCookie+v.Name, "", 0)
	c.Status(http.StatusNoContent)
}

// lockAll closes everything this browser has open. Used when it logs out.
func (h *Hub) lockAll(c *gin.Context) {
	open := loans(c)
	if len(open) == 0 {
		return
	}
	ctx, cancel := finish(c, 3*time.Second)
	defer cancel()
	vms, err := h.store.VMs(ctx)
	if err != nil {
		h.log.Error("could not lock access at logout", "error", err)
	}
	var tasks sync.WaitGroup
	for _, l := range open {
		setCookie(c, grantCookie+l.VM, "", 0)
		for _, v := range vms {
			if v.Name == l.VM {
				tasks.Go(func() { _, _ = h.agents.Ask(ctx, v.ID, wire.Ask{Do: "lock", Grant: l.grant}) })
			}
		}
	}
	tasks.Wait()
}

func (h *Hub) act(c *gin.Context) {
	do, name := c.Param("action"), c.Param("name")
	if !slices.Contains([]string{"start", "stop", "restart"}, do) {
		refuse(c, http.StatusNotFound, "missing")
		return
	}
	v, ok := h.vm(c)
	if !ok {
		return
	}
	id := h.agents.containerID(v.ID, name)
	if id == "" {
		refuse(c, http.StatusNotFound, "gone")
		return
	}
	// Written down first: restarting MyVM itself, or its tunnel, ends the connection before the
	// answer arrives.
	who := h.visitor(c)
	entry, err := h.store.RecordStart(c.Request.Context(), store.AuditEntry{Action: do, Subject: name, VM: &v.Name, Device: who.Label, IP: who.IP.String()})
	if err != nil {
		h.broken(c, err)
		return
	}
	type result struct {
		wire.Answer
		err error
	}
	done := make(chan result, 1)
	ask := wire.Ask{Do: do, Container: id, Grant: h.grant(c, v.Name)}
	ctx, cancel := finish(c, doneWithin)
	go func() {
		defer cancel()
		got, err := h.agents.Ask(ctx, v.ID, ask)
		if !errors.Is(err, errSlow) && !errors.Is(err, errLost) {
			save, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stop()
			if err := h.store.RecordResult(save, entry, err == nil && got.Why == ""); err != nil {
				h.log.Error("could not write to the audit log", "action", do, "error", err)
			}
		}
		done <- result{got, err}
	}()
	late := time.NewTimer(actWithin)
	defer late.Stop()
	select {
	case r := <-done:
		if passed(c, r.Answer, r.err) {
			c.Status(http.StatusNoContent)
		}
	case <-late.C:
		refuse(c, http.StatusGatewayTimeout, "slow")
	}
}
