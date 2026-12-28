// Package hub is the MyVM server: the API for the web app on one port, and the connections
// of the agents on another. The two are separate so that the public address for agents never
// shows the login page.
package hub

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"

	"myvm/deploy"
	"myvm/internal/alert"
	"myvm/internal/auth"
	"myvm/internal/config"
	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/wire"
)

const (
	sessionCookie = "__Host-myvm"
	stepCookie    = "__Host-myvm-step"
	deviceCookie  = "__Host-myvm-device"

	enrolLife = 10 * time.Minute
	deviceAge = 365 * 24 * time.Hour
)

type Hub struct {
	cfg     config.Hub
	store   *store.Store
	auth    *auth.Service
	agents  *Agents
	engine  *alert.Engine
	proxies *proxies
	changes *changes
	log     *slog.Logger
	closing chan struct{}
	alerted atomic.Int64  // counts changes to the list of alerts
	recheck time.Duration // how often an open stream looks if the login is still valid
}

func New(cfg config.Hub, s *store.Store, box *secret.Box, log *slog.Logger) *Hub {
	h := &Hub{
		cfg: cfg, store: s, auth: auth.New(s, box), changes: newChanges(), log: log, closing: make(chan struct{}), recheck: recheckAuth,
		proxies: newProxies(cfg.TrustedProxies, net.DefaultResolver.LookupHost),
	}
	h.agents = NewAgents(s, cfg.LocalAgentToken, h.changes.notify, log)
	h.engine = alert.New(s, box, cfg.Origin, h.watched, func() { h.alerted.Add(1); h.changes.notify() }, log)
	return h
}

// Run serves until ctx ends, then finishes open requests.
func (h *Hub) Run(ctx context.Context) error {
	if err := h.agents.Load(ctx); err != nil {
		return err
	}
	servers := []*http.Server{
		{Addr: h.cfg.WebAddr, Handler: h.Web()},
		{Addr: h.cfg.AgentAddr, Handler: h.agents.Handler()},
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var running sync.WaitGroup
	for _, s := range servers {
		s.ReadHeaderTimeout = 5 * time.Second
		s.IdleTimeout = 2 * time.Minute
		s.MaxHeaderBytes = 32 << 10
		s.ErrorLog = slog.NewLogLogger(h.log.Handler(), slog.LevelWarn)
		running.Go(func() {
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				cancel(err)
			}
		})
	}
	running.Go(func() { h.engine.Run(ctx, h.changes.wait) })
	h.log.Info("MyVM is running", "web", h.cfg.WebAddr, "agents", h.cfg.AgentAddr, "address", h.cfg.Origin)

	tidy := time.NewTimer(time.Minute) // soon after the start, then every hour
	defer tidy.Stop()
loop:
	for {
		select {
		case <-tidy.C:
			if err := h.auth.Tidy(ctx); err != nil {
				h.log.Error("could not remove expired sessions", "error", err)
			}
			if err := h.tidy(ctx, time.Now()); err != nil {
				h.log.Error("could not remove old history", "error", err)
			}
			tidy.Reset(time.Hour)
		case <-ctx.Done():
			break loop
		}
	}
	close(h.closing)
	grace, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	for _, s := range servers {
		if s.Shutdown(grace) != nil {
			s.Close()
		}
	}
	running.Wait()
	h.agents.Close()
	if err := context.Cause(ctx); !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

func (h *Hub) tidy(ctx context.Context, now time.Time) error {
	set, err := h.store.Settings(ctx)
	if err != nil {
		return err
	}
	return errors.Join(h.store.TidyMonitor(ctx, now, days(set.LogDays)), h.agents.Load(ctx))
}

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

func health(w http.ResponseWriter, r *http.Request, s *store.Store) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if s.Ready(ctx) != nil {
		http.Error(w, "database not ready", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func (h *Hub) Web() http.Handler {
	gin.SetMode(gin.ReleaseMode)
	g := gin.New()
	g.HandleMethodNotAllowed = true
	g.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, what any) {
		if what == http.ErrAbortHandler {
			panic(what)
		}
		h.log.Error("a request crashed", "path", c.FullPath(), "error", what)
		refuse(c, http.StatusInternalServerError, "server")
	}))
	g.GET("/healthz", func(c *gin.Context) { health(c.Writer, c.Request, h.store) })
	// Fetched on a VM that is being added, so without a login. It holds no secrets.
	g.GET("/agent.yml", func(c *gin.Context) { c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(deploy.Agent())) })

	if h.cfg.MetricsToken != "" {
		g.GET("/metrics", h.metrics)
	}

	api := g.Group("/api", h.guard)
	api.GET("/session", h.session)
	api.POST("/login/password", h.password)
	api.POST("/login/code", h.code)
	api.POST("/logout", h.logout)

	in := api.Group("", h.loggedIn)
	in.GET("/live", h.live)
	in.GET("/vms/:vm/usage", h.usage)
	in.GET("/vms/:vm/containers/:name/stops", h.stops)
	in.GET("/vms/:vm/containers/:name/log", h.followLog)
	in.GET("/stops/:id", h.stopLog)
	in.GET("/alerts", h.alerts)
	in.GET("/settings", h.settings)
	in.PUT("/settings", h.saveSettings)
	in.POST("/settings/test", h.trySettings)
	in.POST("/settings/chats", h.chats)
	in.PUT("/settings/heartbeat", h.saveHeartbeat)
	in.PUT("/settings/log-days", h.saveLogDays)
	in.GET("/audit", h.audit)
	in.GET("/devices", h.devices)
	in.DELETE("/devices/:id", h.forget)
	in.POST("/enrolments", h.enrolment)
	in.POST("/vms/:vm/key", h.newKey)
	in.POST("/vms/:vm/key/confirm", h.confirmKey)
	in.GET("/access", h.access)
	in.POST("/vms/:vm/access", h.unlock)
	in.DELETE("/vms/:vm/access", h.lock)
	in.GET("/vms/:vm/terminal", h.terminal)
	in.POST("/vms/:vm/containers/:name/:action", h.act)
	return g
}

func refuse(c *gin.Context, code int, why string) { c.AbortWithStatusJSON(code, gin.H{"error": why}) }

func (h *Hub) broken(c *gin.Context, err error) {
	if c.Request.Context().Err() == nil {
		h.log.Error("request failed", "path", c.FullPath(), "error", err)
	}
	refuse(c, http.StatusServiceUnavailable, "server")
}

// guard applies to every API request. A request that changes something must come from
// MyVM's own page: browsers always name the page in Origin, and other sites cannot fake it.
func (h *Hub) guard(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if c.Request.Method != http.MethodGet {
		if c.GetHeader("Origin") != h.cfg.Origin {
			refuse(c, http.StatusForbidden, "origin")
			return
		}
		_ = http.NewResponseController(c.Writer).SetReadDeadline(time.Now().Add(10 * time.Second))
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	}
}

func (h *Hub) loggedIn(c *gin.Context) {
	device, err := h.auth.Check(c.Request.Context(), cookie(c, sessionCookie))
	switch {
	case errors.Is(err, store.ErrNotFound):
		refuse(c, http.StatusUnauthorized, "out")
	case err != nil:
		h.broken(c, err)
	default:
		c.Set("device", device)
	}
}

func cookie(c *gin.Context, name string) string {
	v, _ := c.Request.Cookie(name)
	if v == nil {
		return ""
	}
	return v.Value
}

func setCookie(c *gin.Context, name, value string, life time.Duration) {
	age := int(life.Seconds())
	if value == "" {
		age = -1
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
}

func (h *Hub) visitor(c *gin.Context) auth.Visitor {
	return auth.Visitor{IP: h.proxies.visitor(c.Request), Label: label(c.GetHeader("User-Agent")), Device: cookie(c, deviceCookie)}
}

// refusal translates a failed login. It returns false when err is something else.
func refusal(c *gin.Context, err error) bool {
	var r *auth.Refusal
	if !errors.As(err, &r) {
		return false
	}
	body, code := gin.H{"left": r.Left}, http.StatusUnauthorized
	switch {
	case r.Expired:
		body["error"] = "expired"
	case r.Permanent || !r.Until.IsZero():
		body["error"], code = "blocked", http.StatusForbidden
		if !r.Permanent {
			body["until"] = r.Until.UnixMilli()
		}
	default:
		body["error"] = "wrong"
	}
	c.AbortWithStatusJSON(code, body)
	return true
}

func (h *Hub) session(c *gin.Context) {
	ctx := c.Request.Context()
	_, err := h.auth.Check(ctx, cookie(c, sessionCookie))
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"in": true})
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		h.broken(c, err)
		return
	}
	block, err := h.auth.Blocked(ctx, h.visitor(c))
	if err != nil {
		h.broken(c, err)
		return
	}
	if block != nil {
		refusal(c, block)
		return
	}
	c.JSON(http.StatusOK, gin.H{"in": false})
}

func (h *Hub) password(c *gin.Context) {
	var in struct {
		Username string `json:"username" binding:"required,max=200"`
		Password string `json:"password" binding:"required,max=1000"`
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	step, err := h.auth.Password(c.Request.Context(), h.visitor(c), in.Username, in.Password)
	if err != nil {
		if !refusal(c, err) {
			h.broken(c, err)
		}
		return
	}
	setCookie(c, stepCookie, step, 5*time.Minute)
	c.Status(http.StatusNoContent)
}

func (h *Hub) code(c *gin.Context) {
	var in struct {
		Code string `json:"code" binding:"required,len=6,numeric"`
	}
	if c.ShouldBindJSON(&in) != nil {
		refuse(c, http.StatusBadRequest, "input")
		return
	}
	s, err := h.auth.Code(c.Request.Context(), h.visitor(c), cookie(c, stepCookie), in.Code)
	if err != nil {
		if !refusal(c, err) {
			h.broken(c, err)
		}
		return
	}
	setCookie(c, stepCookie, "", 0)
	setCookie(c, deviceCookie, s.Device, deviceAge)
	setCookie(c, sessionCookie, s.Token, time.Until(s.Until))
	c.Status(http.StatusNoContent)
}

func (h *Hub) logout(c *gin.Context) {
	if _, err := h.auth.Check(c.Request.Context(), cookie(c, sessionCookie)); err == nil {
		h.lockAll(c)
	}
	if err := h.auth.Logout(c.Request.Context(), cookie(c, sessionCookie)); err != nil {
		h.broken(c, err)
		return
	}
	setCookie(c, sessionCookie, "", 0)
	c.Status(http.StatusNoContent)
}

func (h *Hub) audit(c *gin.Context) {
	list, err := h.store.Audit(c.Request.Context(), 200)
	if err != nil {
		h.broken(c, err)
		return
	}
	out := make([]gin.H, 0, len(list))
	for _, e := range list {
		out = append(out, gin.H{
			"id": e.ID, "at": e.At.UnixMilli(), "action": e.Action, "subject": e.Subject, "vm": e.VM, "device": e.Device, "ip": e.IP, "ok": e.OK, "unknown": e.Unknown,
		})
	}
	c.JSON(http.StatusOK, out)
}

func (h *Hub) devices(c *gin.Context) {
	list, err := h.store.Devices(c.Request.Context())
	if err != nil {
		h.broken(c, err)
		return
	}
	mine := c.MustGet("device").(store.Device).ID
	out := make([]gin.H, 0, len(list))
	for _, d := range list {
		out = append(out, gin.H{"id": d.ID, "label": d.Label, "lastUsed": d.LastUsed.UnixMilli(), "current": d.ID == mine})
	}
	c.JSON(http.StatusOK, out)
}

func (h *Hub) forget(c *gin.Context) {
	label, err := h.store.ForgetDevice(c.Request.Context(), c.Param("id"))
	if err == nil {
		h.record(c, "forget-device", label)
	} else if !errors.Is(err, store.ErrNotFound) {
		h.broken(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Hub) enrolment(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
	}
	if c.ShouldBindJSON(&in) != nil || !wire.ValidName(in.Name) {
		refuse(c, http.StatusBadRequest, "name")
		return
	}
	if h.cfg.AgentURL == "" {
		refuse(c, http.StatusConflict, "agent-address")
		return
	}
	token, until := secret.NewToken(), time.Now().Add(enrolLife)
	err := h.store.AllowEnrolment(c.Request.Context(), secret.HashToken(token), in.Name, until)
	if errors.Is(err, store.ErrTaken) {
		refuse(c, http.StatusConflict, "taken")
		return
	} else if err != nil {
		h.broken(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"token": token, "hub": h.cfg.AgentURL, "until": until.UnixMilli()})
}
