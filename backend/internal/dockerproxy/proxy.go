package dockerproxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"myvm/internal/docker"
)

// apiVersion is the Docker API version MyVM is written for (Docker 25 and later). Older and
// newer daemons get the nearest version they support.
var apiVersion = apiVer{1, 44}

const (
	readTimeout   = 20 * time.Second
	actionTimeout = 150 * time.Second // longer than the largest allowed stop delay
)

type Proxy struct {
	docker *http.Client
	mode   Mode
	log    *slog.Logger

	mu      sync.Mutex
	version apiVer
	checked time.Time
}

func New(docker http.RoundTripper, mode Mode, log *slog.Logger) *Proxy {
	return &Proxy{docker: &http.Client{Transport: docker}, mode: mode, log: log}
}

// SocketTransport connects to Docker through its Unix socket.
func SocketTransport(path string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", path)
		},
		DisableCompression: true,
		MaxIdleConns:       10,
		IdleConnTimeout:    time.Minute,
	}
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	req, err := parse(r.Method, r.RequestURI)
	if err != nil {
		p.log.Warn("refused", "method", clip(r.Method), "target", clip(r.RequestURI))
		reply(w, http.StatusForbidden, err.Error())
		return
	}

	ctx := r.Context()
	switch req.endpoint {
	case start, stop, restart:
		// Once sent, an action finishes even if the agent goes away.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), actionTimeout)
		defer cancel()
		if err := p.check(ctx, req); err != nil {
			p.fail(w, req, err)
			return
		}
		p.log.Info("action", "do", string(req.endpoint), "container", req.id)
	case events, logs, stats: // may stay open
	default:
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, readTimeout)
		defer cancel()
	}

	res, err := p.send(ctx, rules[req.endpoint].method, req)
	if err != nil {
		p.fail(w, req, err)
		return
	}
	defer res.Body.Close()

	switch req.endpoint {
	case version:
		err = relay[docker.Version](w, res.Body)
	case info:
		err = relay[docker.Info](w, res.Body)
	case networks:
		err = relay[[]docker.Network](w, res.Body)
	case images:
		err = relay[[]docker.Image](w, res.Body)
	case containers:
		err = relay[[]docker.ListItem](w, res.Body)
	case events:
		err = relay[docker.Event](w, res.Body)
	case stats:
		err = relay[docker.Stats](w, res.Body)
	case inspect:
		var c docker.Container
		if c, err = readContainer(res.Body); err == nil {
			w.Header().Set("Content-Type", "application/json")
			err = json.NewEncoder(w).Encode(c)
		}
	case logs, ping:
		w.Header().Set("Content-Type", "application/octet-stream")
		err = copyFlush(w, res.Body)
	default:
		w.WriteHeader(res.StatusCode)
	}
	if err != nil && r.Context().Err() == nil {
		p.log.Warn("answer cut short", "request", string(req.endpoint), "error", err)
		panic(http.ErrAbortHandler) // tells the agent the answer is incomplete
	}
}

// check decides whether an action may reach Docker. Any doubt means no.
func (p *Proxy) check(ctx context.Context, req request) error {
	if err := permit(p.mode, req.endpoint, None); err != nil {
		return err
	}
	res, err := p.send(ctx, http.MethodGet, request{endpoint: inspect, id: req.id})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	c, err := readContainer(res.Body)
	if err != nil {
		return err
	}
	if c.ID != req.id {
		return errors.New("Docker described another container")
	}
	return permit(p.mode, req.endpoint, Protection(c.ProtectedAs))
}

// readContainer decodes a container and adds its protection. The environment is read here to
// recognise databases and goes no further.
func readContainer(r io.Reader) (docker.Container, error) {
	var c docker.Container
	b, err := io.ReadAll(io.LimitReader(r, 16<<20))
	if err != nil {
		return c, err
	}
	var private struct{ Config struct{ Env []string } }
	if err := json.Unmarshal(b, &private); err != nil {
		return c, errors.New("unreadable container description")
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, errors.New("unreadable container description")
	}
	c.ProtectedAs = string(classify(c.Config.Image, c.Config.Labels, private.Config.Env))
	return c, nil
}

type dockerError struct {
	code    int
	message string
}

func (e *dockerError) Error() string { return e.message }

// send builds a new request for Docker. Headers and body of the caller are never used.
func (p *Proxy) send(ctx context.Context, method string, req request) (*http.Response, error) {
	prefix := ""
	if req.endpoint != version && req.endpoint != ping {
		v, err := p.negotiate(ctx)
		if err != nil {
			return nil, err
		}
		prefix = "/v" + v.String()
	}
	out, err := http.NewRequestWithContext(ctx, method, "http://docker"+prefix+req.upstream(), nil)
	if err != nil {
		return nil, err
	}
	res, err := p.docker.Do(out)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
		defer res.Body.Close()
		var body struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
		return nil, &dockerError{res.StatusCode, body.Message}
	}
	return res, nil
}

func (p *Proxy) negotiate(ctx context.Context) (apiVer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.checked) < time.Minute {
		return p.version, nil
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout) // others wait for this lock
	defer cancel()
	res, err := p.send(ctx, http.MethodGet, request{endpoint: version})
	if err != nil {
		return apiVer{}, err
	}
	defer res.Body.Close()
	var v docker.Version
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&v); err != nil {
		return apiVer{}, errors.New("unreadable Docker version")
	}
	newest, err := parseVer(v.APIVersion)
	if err != nil {
		return apiVer{}, err
	}
	use := apiVersion
	if oldest, err := parseVer(v.MinAPIVersion); err == nil && use.less(oldest) {
		use = oldest
	}
	if newest.less(use) {
		use = newest
	}
	p.version, p.checked = use, time.Now()
	return use, nil
}

func (p *Proxy) fail(w http.ResponseWriter, req request, err error) {
	var de *dockerError
	switch {
	case errors.Is(err, ErrMode), errors.Is(err, errProtected):
		p.log.Warn("refused", "do", string(req.endpoint), "container", req.id, "reason", err)
		reply(w, http.StatusForbidden, err.Error())
	case errors.As(err, &de):
		reply(w, de.code, de.message)
	default:
		p.log.Error("Docker is not answering", "request", string(req.endpoint), "error", err)
		reply(w, http.StatusBadGateway, "Docker is not answering")
	}
}

func reply(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}

// relay copies JSON values one at a time through T, which drops every field T does not name.
func relay[T any](w http.ResponseWriter, r io.Reader) error {
	w.Header().Set("Content-Type", "application/json")
	out := http.NewResponseController(w)
	if err := out.Flush(); err != nil {
		return err
	}
	in, enc := json.NewDecoder(r), json.NewEncoder(w)
	for {
		var v T
		if err := in.Decode(&v); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if err := enc.Encode(v); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
	}
}

func copyFlush(w http.ResponseWriter, r io.Reader) error {
	out := http.NewResponseController(w)
	if err := out.Flush(); err != nil {
		return err
	}
	buf := make([]byte, 16<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
			if ferr := out.Flush(); ferr != nil {
				return ferr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
	}
}

func clip(s string) string {
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}

type apiVer struct{ major, minor int }

func (v apiVer) String() string { return fmt.Sprintf("%d.%d", v.major, v.minor) }

func (v apiVer) less(o apiVer) bool {
	return v.major < o.major || (v.major == o.major && v.minor < o.minor)
}

func parseVer(s string) (apiVer, error) {
	a, b, _ := strings.Cut(s, ".")
	major, err1 := strconv.Atoi(a)
	minor, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || major < 1 || minor < 0 {
		return apiVer{}, fmt.Errorf("unreadable Docker API version %q", clip(s))
	}
	return apiVer{major, minor}, nil
}
