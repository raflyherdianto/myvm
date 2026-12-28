package dockerproxy

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const secret = "hunter2"

// fakeDocker answers like Docker and records what reached it.
type fakeDocker struct {
	mu    sync.Mutex
	seen  []string
	image string
	apis  string
	event chan string
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.seen = append(f.seen, r.Method+" "+r.RequestURI)
	apis := f.apis
	f.mu.Unlock()
	if r.Header.Get("X-Injected") != "" || r.ContentLength > 0 {
		http.Error(w, "caller data reached Docker", 599)
		return
	}
	_, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/version":
		io.WriteString(w, apis)
	case path == "containers/json":
		io.WriteString(w, `[{"Id":"`+id+`","Names":["/web"],"Image":"shop:1","State":"running","Command":"run --password=`+secret+`","Labels":{"k":"`+secret+`"},"Mounts":[{"Source":"/`+secret+`"}],"NetworkSettings":{"Networks":{"shared":{"IPAddress":"172.18.0.2"}}}}]`)
	case strings.HasSuffix(path, "/json"):
		io.WriteString(w, `{"Id":"`+id+`","Name":"/web","Path":"run","Args":["--password=`+secret+`"],"State":{"Status":"running","Running":true},"Config":{"Image":"`+f.image+`","Env":["DB_PASSWORD=`+secret+`"],"Cmd":["`+secret+`"],"Labels":{"traefik.auth":"`+secret+`","com.docker.compose.project":"shop"}},"HostConfig":{"Memory":536870912,"Binds":["/`+secret+`:/x"]},"NetworkSettings":{"Networks":{"shared":{"IPAddress":"172.18.0.2"}}}}`)
	case path == "events":
		w.(http.Flusher).Flush()
		for {
			select {
			case e := <-f.event:
				io.WriteString(w, e+"\n")
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
	case strings.HasSuffix(path, "/logs"):
		io.WriteString(w, "raw log bytes")
	case strings.HasSuffix(path, "/start"):
		w.WriteHeader(http.StatusNotModified)
	case r.Method == "POST":
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"message":"No such thing"}`)
	}
}

func (f *fakeDocker) requests() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.seen, "\n")
}

func setup(t *testing.T, mode Mode, image string) (*httptest.Server, *fakeDocker) {
	t.Helper()
	f := &fakeDocker{image: image, apis: `{"Version":"29.1","ApiVersion":"1.53","MinAPIVersion":"1.44"}`, event: make(chan string)}
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", up.Listener.Addr().String())
	}}
	t.Cleanup(tr.CloseIdleConnections)
	s := httptest.NewServer(New(tr, mode, slog.New(slog.DiscardHandler)))
	t.Cleanup(s.Close)
	return s, f
}

func call(t *testing.T, s *httptest.Server, method, target string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.URL+target, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Injected", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(b)
}

func TestAnswersNeverCarrySecrets(t *testing.T) {
	s, _ := setup(t, Monitor, "shop:1")
	for _, target := range []string{"/containers/json?all=1", "/containers/" + id + "/json"} {
		code, body := call(t, s, "GET", target)
		if code != 200 {
			t.Fatalf("%s: %d %s", target, code, body)
		}
		if strings.Contains(body, secret) || strings.Contains(body, "Env") || strings.Contains(body, "172.18") {
			t.Errorf("%s leaks: %s", target, body)
		}
		if !strings.Contains(body, "web") || !strings.Contains(body, "shared") {
			t.Errorf("%s lost needed fields: %s", target, body)
		}
	}
}

func TestInspectTellsWhyAContainerIsProtected(t *testing.T) {
	s, _ := setup(t, Monitor, "postgres:17")
	if _, body := call(t, s, "GET", "/containers/"+id+"/json"); !strings.Contains(body, `"ProtectedAs":"database"`) {
		t.Errorf("body = %s", body)
	}
}

func TestRefusedRequestsNeverReachDocker(t *testing.T) {
	s, f := setup(t, Terminal, "shop:1")
	for _, c := range [][2]string{
		{"POST", "/containers/create"}, {"POST", "/containers/" + id + "/exec"}, {"DELETE", "/containers/" + id},
		{"GET", "/v1.44/containers/json"}, {"POST", "/containers/" + id + "%2fexec"},
	} {
		if code, _ := call(t, s, c[0], c[1]); code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", c[0], c[1], code)
		}
	}
	if got := f.requests(); got != "" {
		t.Errorf("Docker received: %s", got)
	}
}

func TestStopChecksModeAndProtection(t *testing.T) {
	cases := []struct {
		mode    Mode
		image   string
		action  string
		code    int
		reaches bool
	}{
		{Monitor, "shop:1", "stop", 403, false},
		{Monitor, "shop:1", "start", 403, false},
		{Control, "shop:1", "stop", 204, true},
		{Control, "shop:1", "start", 304, true},
		{Control, "postgres:17", "stop", 403, false},
		{Control, "postgres:17", "restart", 204, true},
		{Control, "myvm-agent:1", "restart", 403, false},
		{Control, "cloudflare/cloudflared", "stop", 403, false},
	}
	for _, c := range cases {
		t.Run(string(c.mode)+" "+c.action+" "+c.image, func(t *testing.T) {
			s, f := setup(t, c.mode, c.image)
			code, body := call(t, s, "POST", "/containers/"+id+"/"+c.action)
			if code != c.code {
				t.Errorf("code = %d %s, want %d", code, body, c.code)
			}
			if got := strings.Contains(f.requests(), "POST /v1.44/containers/"+id+"/"+c.action); got != c.reaches {
				t.Errorf("reached Docker = %v, want %v:\n%s", got, c.reaches, f.requests())
			}
		})
	}
}

func TestActionIsRefusedWhenProtectionIsUnknown(t *testing.T) {
	s, f := setup(t, Control, `x","Env":"not a list`) // breaks the inspect answer
	if code, _ := call(t, s, "POST", "/containers/"+id+"/stop"); code != http.StatusBadGateway {
		t.Errorf("code = %d, want 502", code)
	}
	if strings.Contains(f.requests(), "/stop") {
		t.Error("stop reached Docker without a protection check")
	}
}

func TestEventsArriveOneByOneWithoutLabels(t *testing.T) {
	s, f := setup(t, Monitor, "shop:1")
	res, err := http.Get(s.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	for _, code := range []string{"137", "1"} {
		f.event <- `{"Type":"container","Action":"die","Actor":{"ID":"` + id + `","Attributes":{"name":"web","image":"shop:1","exitCode":"` + code + `","traefik.auth":"` + secret + `","NAME":"` + secret + `"}},"timeNano":1}`
		got := make(chan string, 1)
		go func() { lines.Scan(); got <- lines.Text() }()
		select {
		case line := <-got:
			if !strings.Contains(line, `"exitCode":"`+code+`"`) || strings.Contains(line, secret) {
				t.Errorf("event = %s", line)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("the event was held back")
		}
	}
}

func TestLogsPassThroughUnchanged(t *testing.T) {
	s, _ := setup(t, Monitor, "shop:1")
	if code, body := call(t, s, "GET", "/containers/"+id+"/logs?stdout=1"); code != 200 || body != "raw log bytes" {
		t.Errorf("%d %q", code, body)
	}
}

func TestAPIVersionFitsTheDaemon(t *testing.T) {
	for name, c := range map[string]struct{ answer, want string }{
		"new daemon": {`{"ApiVersion":"1.60","MinAPIVersion":"1.50"}`, "/v1.50/"},
		"current":    {`{"ApiVersion":"1.53","MinAPIVersion":"1.44"}`, "/v1.44/"},
		"old daemon": {`{"ApiVersion":"1.41","MinAPIVersion":"1.12"}`, "/v1.41/"},
	} {
		t.Run(name, func(t *testing.T) {
			s, f := setup(t, Monitor, "shop:1")
			f.mu.Lock()
			f.apis = c.answer
			f.mu.Unlock()
			call(t, s, "GET", "/containers/json")
			if !strings.Contains(f.requests(), "GET "+c.want+"containers/json") {
				t.Errorf("requests:\n%s", f.requests())
			}
		})
	}
	t.Run("strange answer", func(t *testing.T) {
		s, f := setup(t, Monitor, "shop:1")
		f.mu.Lock()
		f.apis = `{"ApiVersion":"1.44/../x","MinAPIVersion":""}`
		f.mu.Unlock()
		if code, _ := call(t, s, "GET", "/containers/json"); code != http.StatusBadGateway {
			t.Errorf("code = %d, want 502", code)
		}
	})
}
