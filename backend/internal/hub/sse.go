package hub

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	livePing    = 25 * time.Second
	recheckAuth = 30 * time.Second
)

// stream sends server-sent events. Whoever uses it must also handle ping, which keeps the
// connection open, and check, which ends it when the login ends.
type stream struct {
	h     *Hub
	c     *gin.Context
	out   *http.ResponseController
	to    io.Writer
	zip   *gzip.Writer
	ping  *time.Ticker
	check *time.Ticker
}

func (h *Hub) stream(c *gin.Context) *stream {
	s := &stream{
		h: h, c: c, out: http.NewResponseController(c.Writer), to: c.Writer,
		ping: time.NewTicker(livePing), check: time.NewTicker(h.recheck),
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("X-Accel-Buffering", "no") // nginx would hold events back
	if strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
		// Updates repeat most of their text, so this saves about nine tenths of the traffic.
		c.Header("Content-Encoding", "gzip")
		s.zip = gzip.NewWriter(c.Writer)
		s.to = s.zip
	}
	return s
}

func (s *stream) close() {
	s.ping.Stop()
	s.check.Stop()
	if s.zip != nil {
		_ = s.zip.Close()
	}
}

func (s *stream) event(name string, v any) bool {
	b, err := json.Marshal(v)
	return err == nil && s.write("event: "+name+"\ndata: "+string(b)+"\n\n")
}

func (s *stream) write(text string) bool {
	_ = s.out.SetWriteDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(s.to, text); err != nil {
		return false
	}
	if s.zip != nil && s.zip.Flush() != nil {
		return false
	}
	return s.out.Flush() == nil
}

func (s *stream) alive() bool { return s.write(": still here\n\n") }

func (s *stream) stillIn() bool {
	if _, err := s.h.auth.Check(s.c.Request.Context(), cookie(s.c, sessionCookie)); err != nil {
		s.event("out", struct{}{})
		return false
	}
	return true
}
