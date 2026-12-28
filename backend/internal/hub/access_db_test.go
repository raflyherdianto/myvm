//go:build db

package hub

import (
	"context"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"myvm/internal/agent"
	"myvm/internal/docker"
	"myvm/internal/secret"
	"myvm/internal/totp"
	"myvm/internal/wire"
)

// engine plays Docker behind an agent.
type engine struct {
	mu   sync.Mutex
	seen []string
	hold chan struct{} // when set, an action waits for it
}

func (e *engine) RoundTrip(r *http.Request) (*http.Response, error) {
	e.mu.Lock()
	e.seen = append(e.seen, r.Method+" "+r.URL.Path)
	hold := e.hold
	e.mu.Unlock()
	if hold != nil {
		<-hold
	}
	status, body := http.StatusNoContent, ""
	if strings.Contains(r.URL.Path, strings.Repeat("d", 64)) && strings.HasSuffix(r.URL.Path, "/stop") {
		status, body = http.StatusForbidden, `{"message":"this container is protected"}`
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func (e *engine) requests() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.seen)
}

// guarded adds a VM the way the page does it, with a real agent in front of a pretend Docker.
func (x *site) guarded(name, mode string, prepare func(dir string)) (token string, docked *engine) {
	x.t.Helper()
	code, body := x.call("POST", "/api/enrolments", `{"name":"`+name+`"}`)
	if code != 200 {
		x.t.Fatal(code, body)
	}
	token = body["token"].(string)
	l, err := agent.NewLink(strings.Replace(x.hub.URL, "http", "ws", 1))
	if err != nil {
		x.t.Fatal(err)
	}
	quiet := slog.New(slog.DiscardHandler)
	docked = &engine{}
	client := docker.NewClient(docked)
	l.Token, l.Dir, l.Log = token, x.t.TempDir(), quiet
	if prepare != nil {
		prepare(l.Dir)
	}
	l.Hello = wire.Hello{Protocol: wire.Protocol, Mode: mode}
	l.BeatEvery, l.MinWait, l.RefusedWait = 100*time.Millisecond, 20*time.Millisecond, 200*time.Millisecond
	l.Latest = func() *wire.Beat {
		return &wire.Beat{RAMTotalMB: 1000, Containers: []wire.Container{
			{ID: strings.Repeat("a", 64), Name: "web", State: "running"},
			{ID: strings.Repeat("d", 64), Name: "db", State: "running", ProtectedAs: "database"},
		}}
	}
	l.Access = agent.NewAccess(l.Dir, mode, quiet)
	desk := &agent.Desk{Access: l.Access, Docker: client, Watcher: agent.NewWatcher(client, func(agent.Stop) {}, quiet), Changed: func() {}, Log: quiet}
	desk.Relay = agent.NewRelay(l.Access, echo(x.t), l.Relay, quiet)
	l.Answer = desk.Answer
	x.run(l)
	x.await(name+" sends data", func() bool { return x.seenContainers(name) == 2 })
	return token, docked
}

func (x *site) find(name string) VMView {
	x.t.Helper()
	list, err := x.fleet(context.Background())
	if err != nil {
		x.t.Fatal(err)
	}
	for _, v := range list {
		if v.Name == name {
			return v
		}
	}
	return VMView{}
}

func (x *site) seenContainers(name string) int { return len(x.find(name).Containers) }

type written struct {
	Action, Subject, VM string
	OK                  bool
}

func (x *site) written() []written {
	x.t.Helper()
	list, err := x.store.Audit(context.Background(), 100)
	if err != nil {
		x.t.Fatal(err)
	}
	var out []written
	for _, e := range list {
		w := written{Action: e.Action, Subject: e.Subject, OK: e.OK}
		if e.VM != nil {
			w.VM = *e.VM
		}
		out = append(out, w)
	}
	return out
}

func (x *site) wrote(w written) {
	x.t.Helper()
	if !slices.Contains(x.written(), w) {
		x.t.Errorf("the audit log misses %+v, it has %+v", w, x.written())
	}
}

func TestAccessFromTheFirstQRCodeToAnAction(t *testing.T) {
	x := open(t)
	x.login()
	token, docked := x.guarded("vm-2", "control", nil)
	if x.find("vm-2").HasKey {
		t.Error("there is no key yet")
	}
	if code, body := x.call("POST", "/api/vms/vm-2/access", `{"mode":"control","code":"123456"}`); code != 409 || body["error"] != "no-key" {
		t.Errorf("without a key: %d %v", code, body)
	}

	if code, body := x.call("POST", "/api/vms/vm-2/key", `{"token":"another"}`); code != 409 || body["error"] != "no-offer" {
		t.Errorf("a page that did not add this VM: %d %v", code, body)
	}
	code, body := x.call("POST", "/api/vms/vm-2/key", `{"token":"`+token+`"}`)
	text, _ := body["secret"].(string)
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(text)
	if code != 200 || err != nil || body["uri"] != "otpauth://totp/MyVM:vm-2?secret="+text+"&issuer=MyVM" {
		t.Fatalf("%d %v", code, body)
	}
	now := totp.StepAt(time.Now())
	if code, body := x.call("POST", "/api/vms/vm-2/key/confirm", `{"token":"`+token+`","code":"`+totp.Code(key, now+1000)+`"}`); code != 403 || body["error"] != "wrong" {
		t.Errorf("%d %v", code, body)
	}
	if code, body := x.call("POST", "/api/vms/vm-2/key/confirm", `{"token":"`+token+`","code":"`+totp.Code(key, now)+`"}`); code != 204 {
		t.Fatalf("%d %v", code, body)
	}
	if code, body := x.call("POST", "/api/vms/vm-2/key", `{"token":"`+token+`"}`); code != 409 || body["error"] != "no-offer" {
		t.Errorf("the key was shown again: %d %v", code, body)
	}
	x.await("the page knows about the key", func() bool { return x.find("vm-2").HasKey })
	x.wrote(written{"show-key", "", "vm-2", true})

	if code, body := x.call("POST", "/api/vms/vm-2/containers/web/stop", ""); code != 403 || body["error"] != "locked" {
		t.Errorf("without access: %d %v", code, body)
	}
	x.wrote(written{"stop", "web", "vm-2", false})
	if code, body := x.call("POST", "/api/vms/vm-2/access", `{"mode":"control","code":"`+totp.Code(key, now)+`"}`); code != 403 || body["error"] != "wrong" || body["left"] != 4.0 {
		t.Errorf("a used code: %d %v", code, body)
	}
	x.wrote(written{"code-failed", "", "vm-2", false})
	if code, body := x.call("POST", "/api/vms/vm-2/access", `{"mode":"terminal","code":"`+totp.Code(key, now+1)+`"}`); code != 403 || body["error"] != "mode" {
		t.Errorf("above the ceiling: %d %v", code, body)
	}
	code, body = x.call("POST", "/api/vms/vm-2/access", `{"mode":"control","code":"`+totp.Code(key, now+1)+`"}`)
	until, _ := body["until"].(float64)
	if left := time.Until(time.UnixMilli(int64(until))); code != 200 || left < 29*time.Minute || left > 30*time.Minute || len(body) != 1 {
		t.Fatalf("%d %v, %v left", code, body, left)
	}
	x.wrote(written{"open-control", "", "vm-2", true})

	res := x.request("GET", "/api/access", "")
	raw, _ := io.ReadAll(res.Body)
	var open []map[string]any
	if json.Unmarshal(raw, &open); len(open) != 1 || open[0]["vm"] != "vm-2" || open[0]["mode"] != "control" || open[0]["until"] != until || len(open[0]) != 3 {
		t.Errorf("open access: %s", raw)
	}

	for _, do := range []string{"stop", "start", "restart"} {
		if code, body := x.call("POST", "/api/vms/vm-2/containers/web/"+do, ""); code != 204 {
			t.Errorf("%s: %d %v", do, code, body)
		}
		x.wrote(written{do, "web", "vm-2", true})
	}
	web := "POST /containers/" + strings.Repeat("a", 64)
	if got := docked.requests(); !slices.Equal(got, []string{web + "/stop", web + "/start", web + "/restart"}) {
		t.Errorf("Docker got %v", got)
	}
	if code, body := x.call("POST", "/api/vms/vm-2/containers/db/stop", ""); code != 403 || body["error"] != "protected" {
		t.Errorf("a database: %d %v", code, body)
	}
	for path, want := range map[string]string{"web/remove": "missing", "web/exec": "missing", "other/stop": "gone"} {
		if code, body := x.call("POST", "/api/vms/vm-2/containers/"+path, ""); code != 404 || body["error"] != want {
			t.Errorf("%s: %d %v", path, code, body)
		}
	}

	mine := maps.Clone(x.jar)
	if code, _ := x.call("DELETE", "/api/vms/vm-2/access", ""); code != 204 || x.jar[grantCookie+"vm-2"] != "" {
		t.Errorf("lock: %d, cookie %q", code, x.jar[grantCookie+"vm-2"])
	}
	x.jar = mine // someone kept the cookie
	if code, body := x.call("POST", "/api/vms/vm-2/containers/web/stop", ""); code != 403 || body["error"] != "locked" {
		t.Errorf("a copied cookie after locking: %d %v", code, body)
	}

	// The database must not hold the key or the access that was open.
	db, err := sql.Open("pgx", x.db)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	grant := mine[grantCookie+"vm-2"]
	grant = grant[strings.LastIndex(grant, ".")+1:]
	for _, table := range []string{"admin", "vm", "enrolment", "audit", "session", "trusted_device", "login_block", "setting", "alert", "notice"} {
		var all string
		if err := db.QueryRow(`SELECT coalesce(string_agg(t::text, ' '), '') FROM ` + table + ` t`).Scan(&all); err != nil {
			t.Fatal(table, err)
		}
		if strings.Contains(all, text) || strings.Contains(all, grant) {
			t.Errorf("table %s holds a secret of the VM", table)
		}
	}
}

// The page asks for the QR code as soon as the VM is connected. Between enrolling and the first
// words of the agent, neither its mode nor the way to reach it is known.
func TestAVMIsNotConnectedBeforeItsAgentSaysHello(t *testing.T) {
	x := open(t)
	x.login()
	_, body := x.call("POST", "/api/enrolments", `{"name":"vm-2"}`)
	token := body["token"].(string)
	res, err := http.Post(x.hub.URL+wire.EnrolPath, "application/json", strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil || res.StatusCode != 200 {
		t.Fatal(res, err)
	}
	var a wire.EnrolAnswer
	if err := json.NewDecoder(res.Body).Decode(&a); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if v := x.find("vm-2"); v.Name == "" || v.Link == "live" {
		t.Errorf("after enrolling: %+v", v)
	}
	l, err := agent.NewLink(strings.Replace(x.hub.URL, "http", "ws", 1))
	if err != nil {
		t.Fatal(err)
	}
	l.Dir, l.Log = t.TempDir(), slog.New(slog.DiscardHandler)
	if err := os.WriteFile(filepath.Join(l.Dir, "credential"), []byte(a.Credential), 0o600); err != nil {
		t.Fatal(err)
	}
	l.Hello = wire.Hello{Protocol: wire.Protocol, Mode: "control"}
	x.run(l)
	x.await("vm-2 is connected", func() bool { return x.find("vm-2").Link == "live" })
	if v := x.find("vm-2"); v.Ceiling != "control" {
		t.Errorf("connected with the wrong mode: %+v", v)
	}
}

func withKey(key []byte) func(string) {
	return func(dir string) {
		if err := agent.WriteKey(dir, key, 0); err != nil {
			panic(err)
		}
	}
}

func (x *site) unlock(vm string, key []byte, step int64) {
	x.t.Helper()
	if code, body := x.call("POST", "/api/vms/"+vm+"/access", `{"mode":"control","code":"`+totp.Code(key, totp.StepAt(time.Now())+step)+`"}`); code != 200 {
		x.t.Fatalf("%s: %d %v", vm, code, body)
	}
}

func TestAccessToOneVMSaysNothingAboutAnother(t *testing.T) {
	x := open(t)
	x.login()
	key, other := totp.NewSecret(), totp.NewSecret()
	x.guarded("vm-2", "control", withKey(key))
	_, docked := x.guarded("vm-3", "control", withKey(other))
	x.unlock("vm-2", key, 0)
	x.jar[grantCookie+"vm-3"] = x.jar[grantCookie+"vm-2"]
	if code, body := x.call("POST", "/api/vms/vm-3/containers/web/stop", ""); code != 403 || body["error"] != "locked" || len(docked.requests()) != 0 {
		t.Errorf("%d %v", code, body)
	}
}

func TestLoggingOutLocksEverything(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	_, docked := x.guarded("vm-2", "control", withKey(key))
	x.unlock("vm-2", key, 0)
	kept := x.jar[grantCookie+"vm-2"]
	x.call("POST", "/api/logout", "")
	if len(x.jar) != 1 { // the trusted device stays
		t.Errorf("cookies after logout: %v", slices.Collect(maps.Keys(x.jar)))
	}
	for _, r := range [][2]string{{"GET", "/api/access"}, {"POST", "/api/vms/vm-2/access"}, {"DELETE", "/api/vms/vm-2/access"}, {"POST", "/api/vms/vm-2/key"}, {"POST", "/api/vms/vm-2/key/confirm"}, {"POST", "/api/vms/vm-2/containers/web/stop"}} {
		x.jar[grantCookie+"vm-2"] = kept
		if code, body := x.call(r[0], r[1], "{}"); code != 401 || body["error"] != "out" {
			t.Errorf("%s %s = %d %v", r[0], r[1], code, body)
		}
	}
	// Another session cannot use what the first one had open.
	next := secret.NewToken()
	if err := x.store.OpenSession(context.Background(), secret.HashToken(next), secret.HashToken("device"), "Firefox", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	x.jar[sessionCookie] = next
	x.jar[grantCookie+"vm-2"] = kept
	if code, body := x.call("POST", "/api/vms/vm-2/containers/web/stop", ""); code != 403 || body["error"] != "locked" || len(docked.requests()) != 0 {
		t.Errorf("%d %v", code, body)
	}
}

func TestAnActionIsRecordedAlsoWhenThePageGoesAway(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	_, docked := x.guarded("vm-2", "control", withKey(key))
	x.unlock("vm-2", key, 0)
	docked.hold = make(chan struct{})
	ctx, leave := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "POST", x.web.URL+"/api/vms/vm-2/containers/web/stop", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", origin)
	for k, v := range x.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if res, err := http.DefaultClient.Do(req); err == nil {
			res.Body.Close()
		}
	}()
	x.await("Docker is asked", func() bool { return len(docked.requests()) == 1 })
	leave()
	<-gone
	close(docked.hold)
	x.await("the stop is in the audit log", func() bool { return slices.Contains(x.written(), written{"stop", "web", "vm-2", true}) })
}

func TestLockingWorksWhileActionsAreRunning(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	_, docked := x.guarded("vm-2", "control", withKey(key))
	x.unlock("vm-2", key, 0)
	docked.hold = make(chan struct{})
	mine := maps.Clone(x.jar)
	var tasks sync.WaitGroup
	for range 10 {
		req, err := http.NewRequest("POST", x.web.URL+"/api/vms/vm-2/containers/web/restart", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		for k, v := range mine {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		tasks.Go(func() {
			if res, err := http.DefaultClient.Do(req); err == nil {
				res.Body.Close()
			}
		})
	}
	x.await("ten actions run", func() bool { return len(docked.requests()) == 10 })
	if code, body := x.call("POST", "/api/vms/vm-2/containers/web/restart", ""); code != 429 || body["error"] != "busy" {
		t.Errorf("one more: %d %v", code, body)
	}
	x.call("DELETE", "/api/vms/vm-2/access", "")
	close(docked.hold)
	tasks.Wait()
	x.jar = mine
	if code, body := x.call("POST", "/api/vms/vm-2/containers/web/restart", ""); code != 403 || body["error"] != "locked" {
		t.Errorf("the agent did not hear that access was locked: %d %v", code, body)
	}
}

// Restarting the hub or a tunnel from MyVM cuts the connection before the answer arrives.
func TestAnActionWithoutAnAnswerIsRecordedAsUnknown(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	_, docked := x.guarded("vm-2", "control", withKey(key))
	x.unlock("vm-2", key, 0)
	docked.hold = make(chan struct{})
	defer close(docked.hold)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if code, body := x.call("POST", "/api/vms/vm-2/containers/web/restart", ""); code != 504 || body["error"] != "slow" {
			t.Errorf("%d %v", code, body)
		}
	}()
	x.await("Docker is asked", func() bool { return len(docked.requests()) == 1 })
	x.agents.mu.Lock()
	for _, l := range x.agents.links {
		l.conn.CloseNow()
	}
	x.agents.mu.Unlock()
	<-done
	list, err := x.store.Audit(context.Background(), 1)
	if err != nil || list[0].Action != "restart" || list[0].OK || !list[0].Unknown {
		t.Errorf("%+v %v", list, err)
	}
}

func TestAnActionOnADisconnectedVM(t *testing.T) {
	x := open(t)
	x.login()
	key := totp.NewSecret()
	x.guarded("vm-2", "control", withKey(key))
	x.unlock("vm-2", key, 0)
	x.agents.mu.Lock()
	for id := range x.agents.links {
		delete(x.agents.links, id)
	}
	x.agents.mu.Unlock()
	if code, body := x.call("POST", "/api/vms/vm-2/containers/web/stop", ""); code != 409 || body["error"] != "offline" {
		t.Errorf("%d %v", code, body)
	}
	if code, _ := x.call("DELETE", "/api/vms/vm-2/access", ""); code != 204 || x.jar[grantCookie+"vm-2"] != "" {
		t.Errorf("locking must always work for the page: %d", code)
	}
}
