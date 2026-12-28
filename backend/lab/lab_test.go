//go:build lab

// Package lab checks MyVM against a real Docker. The tests run inside a pretend VM, see
// lab.sh. The proxy and the agent run as containers with the same limits as in production.
package lab

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"myvm/internal/agent"
)

const (
	alpine = "alpine:3.25"
	secret = "hunter2-secret"
	socket = "/var/lib/docker/volumes/myvm-proxy/_data/docker.sock"
)

func sh(t *testing.T, script string) string {
	t.Helper()
	out, err := exec.Command("sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestMain(m *testing.M) {
	clean := func() {
		exec.Command("sh", "-c", `docker ps -aq | xargs -r docker rm -f; docker volume rm -f myvm-proxy`).Run()
	}
	clean()
	if out, err := exec.Command("sh", "-c", `set -e
		tar -C /lab -c agent | docker import - myvm-agent:lab
		docker tag `+alpine+` postgres:17
		docker tag `+alpine+` cloudflare/cloudflared:1
		docker tag `+alpine+` myvm-backend:lab`).CombinedOutput(); err != nil {
		fmt.Printf("setup: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	clean()
	os.Exit(code)
}

// startProxy runs the proxy as in production: no network, no capabilities, read-only.
func startProxy(t *testing.T, mode string) *http.Client {
	t.Helper()
	sh(t, `docker rm -f myvm-docker-proxy >/dev/null 2>&1
		docker run -d --name myvm-docker-proxy --network none --read-only --cap-drop ALL \
			--security-opt no-new-privileges --memory 64m --label myvm.role=docker-proxy \
			-v /var/run/docker.sock:/var/run/docker.sock -v myvm-proxy:/run/myvm \
			-e MYVM_MODE=`+mode+` myvm-agent:lab /agent docker-proxy`)
	c := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	for range 100 {
		if res, err := c.Get("http://x/_ping"); err == nil {
			res.Body.Close()
			return c
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the proxy did not start:\n" + sh(t, "docker logs myvm-docker-proxy 2>&1"))
	return nil
}

// direct connects straight to Docker, around the proxy.
func direct() *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/docker.sock")
	}}}
}

func ask(t *testing.T, c *http.Client, method, target, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, "http://x"+target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func running(t *testing.T, name string) bool {
	return sh(t, "docker inspect -f '{{.State.Running}}' "+name) == "true"
}

func TestProxyLimitsDocker(t *testing.T) {
	c := startProxy(t, "control")
	run := func(name, options, image string) string {
		return sh(t, "docker run -d --name "+name+" "+options+" "+image+" sleep 600")
	}
	app := run("app", "-e DB_PASSWORD="+secret+" -l auth="+secret, alpine)
	containers := sh(t, "docker ps -aq | wc -l")

	t.Run("dangerous requests are refused", func(t *testing.T) {
		for _, r := range [][3]string{
			{"POST", "/containers/create?name=evil", `{"Image":"` + alpine + `","HostConfig":{"Privileged":true,"Binds":["/:/host"]}}`},
			{"POST", "/v1.44/containers/create?name=evil", `{"Image":"` + alpine + `"}`},
			{"POST", "/containers%2fcreate?name=evil", `{"Image":"` + alpine + `"}`},
			{"POST", "/containers/" + app + "/exec", `{"Cmd":["id"]}`},
			{"DELETE", "/containers/" + app + "?force=1", ""},
			{"POST", "/containers/" + app + "/kill", ""},
			{"POST", "/containers/prune", ""},
			{"POST", "/containers/app/stop", ""},
			{"GET", "/containers/" + app + "/archive?path=/etc", ""},
			{"POST", "/images/create?fromImage=busybox", ""},
			{"GET", "/volumes", ""},
		} {
			if code, body := ask(t, c, r[0], r[1], r[2]); code != http.StatusForbidden {
				t.Errorf("%s %s = %d %s", r[0], r[1], code, body)
			}
		}
		if now := sh(t, "docker ps -aq | wc -l"); now != containers {
			t.Errorf("containers changed from %s to %s", containers, now)
		}
		if !running(t, "app") {
			t.Error("app was stopped")
		}
	})

	t.Run("the same requests work without the proxy", func(t *testing.T) {
		code, body := ask(t, direct(), "POST", "/containers/create?name=evil", `{"Image":"`+alpine+`","HostConfig":{"Privileged":true,"Binds":["/:/host"]}}`)
		if code != http.StatusCreated {
			t.Errorf("create = %d %s", code, body)
		}
		if code, body = ask(t, direct(), "DELETE", "/containers/evil?force=1", ""); code != http.StatusNoContent {
			t.Errorf("delete = %d %s", code, body)
		}
		if _, body = ask(t, direct(), "GET", "/containers/"+app+"/json", ""); !strings.Contains(body, secret) {
			t.Error("the secret is not in Docker's own answer, so the leak test proves nothing")
		}
	})

	t.Run("answers carry no secrets", func(t *testing.T) {
		for _, target := range []string{"/containers/json?all=1", "/containers/" + app + "/json", "/info", "/networks", "/images/json",
			fmt.Sprintf("/events?since=%d&until=%d", time.Now().Add(-time.Hour).Unix(), time.Now().Unix()+1)} {
			code, body := ask(t, c, "GET", target, "")
			if code != 200 || len(body) < 10 {
				t.Errorf("%s = %d %s", target, code, body)
			}
			if strings.Contains(body, secret) {
				t.Errorf("%s leaks a secret", target)
			}
		}
	})

	t.Run("important containers cannot be stopped", func(t *testing.T) {
		own := sh(t, "docker inspect -f '{{.Id}}' myvm-docker-proxy")
		sh(t, `mkdir -p /tmp/db && printf 'FROM `+alpine+`\nENV PG_MAJOR=17\n' > /tmp/db/Dockerfile && docker build -q -t shop-db /tmp/db`)
		for name, image := range map[string]string{"db": "postgres:17", "tunnel": "cloudflare/cloudflared:1", "hub": "myvm-backend:lab", "customdb": "shop-db"} {
			id := run(name, "", image)
			if code, _ := ask(t, c, "POST", "/containers/"+id+"/stop?t=0", ""); code != http.StatusForbidden || !running(t, name) {
				t.Errorf("stop %s = %d, running = %v", name, code, running(t, name))
			}
		}
		for _, action := range []string{"stop", "restart"} {
			if code, _ := ask(t, c, "POST", "/containers/"+own+"/"+action, ""); code != http.StatusForbidden {
				t.Errorf("%s of the proxy itself = %d", action, code)
			}
		}
		id := sh(t, "docker inspect -f '{{.Id}}' db")
		if code, body := ask(t, c, "POST", "/containers/"+id+"/restart?t=0", ""); code != http.StatusNoContent || !running(t, "db") {
			t.Errorf("restart of a database = %d %s", code, body)
		}
	})

	t.Run("an ordinary container can be stopped and started", func(t *testing.T) {
		if code, body := ask(t, c, "POST", "/containers/"+app+"/stop?t=0", ""); code != http.StatusNoContent || running(t, "app") {
			t.Errorf("stop = %d %s", code, body)
		}
		if code, body := ask(t, c, "POST", "/containers/"+app+"/start", ""); code != http.StatusNoContent || !running(t, "app") {
			t.Errorf("start = %d %s", code, body)
		}
	})

	t.Run("monitor mode changes nothing", func(t *testing.T) {
		c := startProxy(t, "monitor")
		for _, action := range []string{"start", "stop", "restart"} {
			if code, _ := ask(t, c, "POST", "/containers/"+app+"/"+action, ""); code != http.StatusForbidden {
				t.Errorf("%s = %d", action, code)
			}
		}
		if code, _ := ask(t, c, "GET", "/containers/json", ""); code != 200 {
			t.Errorf("reading = %d", code)
		}
	})
	sh(t, "docker rm -f app db tunnel hub customdb")
}

// records collects what the agent container prints.
type records struct {
	mu  sync.Mutex
	all []agent.Stop
}

func (r *records) find(match func(agent.Stop) bool) []agent.Stop {
	r.mu.Lock()
	defer r.mu.Unlock()
	var found []agent.Stop
	for _, s := range r.all {
		if match(s) {
			found = append(found, s)
		}
	}
	return found
}

func (r *records) wait(t *testing.T, name string, count int) []agent.Stop {
	t.Helper()
	var got []agent.Stop
	for range 150 {
		if got = r.find(func(s agent.Stop) bool { return s.Name == name }); len(got) >= count {
			return got
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s: %d of %d records: %+v\n%s", name, len(got), count, got, sh(t, "docker logs --tail 20 myvm-watch 2>&1 >/dev/null"))
	return nil
}

// startAgent runs the agent as in production: not root, no network, no Docker socket.
func startAgent(t *testing.T) *records {
	t.Helper()
	sh(t, `docker rm -f myvm-watch >/dev/null 2>&1
		docker run -d --name myvm-watch --network none --read-only --cap-drop ALL --user 65532:65532 \
			--security-opt no-new-privileges --memory 64m --label myvm.role=agent \
			-v myvm-proxy:/run/myvm:ro myvm-agent:lab /agent watch`)
	r := &records{}
	cmd := exec.Command("docker", "logs", "-f", "myvm-watch")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	go func() {
		lines := bufio.NewReader(out)
		for {
			b, err := lines.ReadBytes('\n')
			if err != nil {
				return
			}
			var s agent.Stop
			if json.Unmarshal(bytes.TrimSpace(b), &s) == nil {
				r.mu.Lock()
				r.all = append(r.all, s)
				r.mu.Unlock()
			}
		}
	}()
	time.Sleep(time.Second)
	return r
}

func logText(s agent.Stop) string {
	var b strings.Builder
	for _, l := range s.Logs {
		b.WriteString(l.Text + "\n")
	}
	return b.String()
}

func TestBlackBoxExplainsStops(t *testing.T) {
	startProxy(t, "monitor")
	sh(t, `docker run --name before `+alpine+` sh -c 'echo old words; exit 7' || true`)
	r := startAgent(t)

	expect := func(name string, count int, reason agent.Reason, exit int, words string) {
		t.Helper()
		for _, s := range r.wait(t, name, count) {
			if s.Reason != reason || s.ExitCode != exit || !strings.Contains(logText(s), words) {
				t.Errorf("%s: reason %q, exit %d, error %q, logs:\n%s", name, s.Reason, s.ExitCode, s.LogError, logText(s))
			}
		}
	}

	sh(t, `docker run -d --name oom --memory 32m `+alpine+` sh -c 'echo loading rows; sleep 0.5; exec tail /dev/zero'`)
	sh(t, `docker run -d --name oomchild --memory 32m `+alpine+` sh -c 'echo parent waits; tail /dev/zero; echo child died; exit 1'`)
	sh(t, `docker run -d --name crash `+alpine+` sh -c 'echo cannot reach database >&2; exit 3'`)
	sh(t, `docker run -d --name done `+alpine+` sh -c 'echo migrated; exit 0'`)
	sh(t, `docker run -d --rm --name gone `+alpine+` sh -c 'echo last words; sleep 1; exit 5'`)
	sh(t, `docker run -d --name loop --restart on-failure:3 `+alpine+` sh -c 'echo attempt; exit 9'`)
	sh(t, `docker run -d -t --name tty `+alpine+` sh -c 'printf "\033[31mred words\033[0m\n"; exit 4'`)
	sh(t, `docker run -d --init --name stopped `+alpine+` sh -c 'echo serving; sleep 600' && sleep 0.5 && docker stop -t 2 stopped`)
	sh(t, `docker run -d --name forced `+alpine+` sh -c 'echo stubborn; sleep 600' && sleep 0.5 && docker rm -f forced`)
	sh(t, `mkdir -p /tmp/shop && cd /tmp/shop &&
		printf 'services:\n  web:\n    image: `+alpine+`\n    container_name: web\n    init: true\n    command: sh -c "echo version one; sleep 600"\n' > compose.yml &&
		docker compose up -d && sleep 0.5 && docker compose up -d --force-recreate -t 2`)

	expect("before", 1, agent.Crashed, 7, "old words")
	expect("oom", 1, agent.OutOfMemory, 137, "loading rows")
	expect("oomchild", 1, agent.OutOfMemory, 1, "child died")
	expect("crash", 1, agent.Crashed, 3, "cannot reach database")
	expect("done", 1, agent.Finished, 0, "migrated")
	expect("gone", 1, agent.Crashed, 5, "last words")
	expect("loop", 4, agent.Crashed, 9, "attempt")
	expect("tty", 1, agent.Crashed, 4, "red words")
	expect("stopped", 1, agent.StoppedOutside, 143, "serving")
	expect("forced", 1, agent.StoppedOutside, 137, "stubborn")
	for _, s := range r.find(func(s agent.Stop) bool { return s.Name == "loop" }) {
		if strings.Count(logText(s), "attempt") != 1 {
			t.Errorf("a run in the restart loop holds logs of another run:\n%s", logText(s))
		}
	}
	time.Sleep(time.Second)
	web := r.find(func(s agent.Stop) bool { return strings.Contains(logText(s), "version one") })
	if len(web) != 1 || web[0].Reason != agent.StoppedOutside {
		t.Errorf("recreated container: %+v", web)
	}
}

func TestBlackBoxSurvivesAProxyRestart(t *testing.T) {
	startProxy(t, "monitor")
	r := startAgent(t)
	sh(t, `docker run -d --name steady `+alpine+` sh -c 'echo before; sleep 4; echo after; exit 6'`)
	time.Sleep(500 * time.Millisecond)
	sh(t, `docker restart -t 1 myvm-docker-proxy`)
	s := r.wait(t, "steady", 1)
	time.Sleep(time.Second)
	if s = r.wait(t, "steady", 1); len(s) != 1 || s[0].ExitCode != 6 || !strings.Contains(logText(s[0]), "before\nafter") {
		t.Errorf("got %+v", s)
	}
}

// TestShortLivedContainers measures how often the logs of containers that vanish at once are
// caught. It reports the numbers and only fails when a stop itself goes missing.
func TestShortLivedContainers(t *testing.T) {
	startProxy(t, "monitor")
	r := startAgent(t)
	for _, c := range []struct {
		name     string
		script   string
		parallel int
	}{
		{"instant", "", 5},
		{"short", "sleep 0.2;", 5},
		{"crowd", "", 20},
		{"wordy", "seq 5000;", 5},
	} {
		const total = 50
		var wg sync.WaitGroup
		slots := make(chan struct{}, c.parallel)
		for i := range total {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				exec.Command("docker", "run", "--rm", "--name", fmt.Sprintf("%s-%d", c.name, i), alpine,
					"sh", "-c", fmt.Sprintf("%s echo word-%d; exit 1", c.script, i)).Run()
			})
		}
		wg.Wait()
		mine := func(s agent.Stop) bool { return strings.HasPrefix(s.Name, c.name+"-") }
		for range 50 {
			if len(r.find(mine)) == total {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		stops := r.find(mine)
		logged, errors := 0, map[string]int{}
		for _, s := range stops {
			if strings.Contains(logText(s), "word-"+strings.TrimPrefix(s.Name, c.name+"-")) {
				logged++
			} else {
				errors[s.LogError]++
			}
		}
		t.Logf("RESULT %s: stops %d/%d, logs %d/%d, without logs: %v", c.name, len(stops), total, logged, total, errors)
		if len(stops) != total {
			t.Errorf("%s: %d of %d stops recorded", c.name, len(stops), total)
		}
	}
}

// TestMemoryUse reports what the agent and the proxy need while following many containers.
func TestMemoryUse(t *testing.T) {
	startProxy(t, "monitor")
	startAgent(t)
	sh(t, `for i in $(seq 30); do docker run -d --name busy$i `+alpine+` sh -c 'while true; do echo "request served in 12 ms, path /produk"; sleep 0.1; done' >/dev/null; done`)
	time.Sleep(10 * time.Second)
	t.Log("RESULT 30 containers, 10 lines per second each:\n" +
		sh(t, `docker stats --no-stream --format '{{.Name}} memory {{.MemUsage}} cpu {{.CPUPerc}}' myvm-watch myvm-docker-proxy`))
	sh(t, `docker ps -q --filter name=busy | xargs docker rm -f >/dev/null`)
}
