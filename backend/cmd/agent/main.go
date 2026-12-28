// Command agent runs on every VM. The same binary is the agent itself and the Docker proxy
// that stands between the agent and the Docker socket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"myvm/internal/agent"
	"myvm/internal/buildinfo"
	"myvm/internal/docker"
	"myvm/internal/dockerproxy"
	"myvm/internal/wire"
)

const usage = `usage: agent <command>

  run            watch this VM and report to the hub
                 (settings: MYVM_HUB, MYVM_TOKEN, MYVM_NAME, MYVM_NOTE, MYVM_MODE, MYVM_SSH,
                 MYVM_DATA, MYVM_DISK)
  docker-proxy   guard the Docker socket (settings: MYVM_MODE, MYVM_DOCKER_SOCKET, MYVM_PROXY_SOCKET)
  new-qr         make a new code for this VM and lock all open access
  watch          print a record for every container that stops
  version        print the version`

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	var err error
	switch os.Args[1] {
	case "run":
		err = report(ctx, log)
	case "docker-proxy":
		err = proxy(ctx, log)
	case "new-qr":
		err = newQR(dataDir(), os.Stdin, os.Stdout)
	case "watch":
		err = watch(ctx, log)
	case "version":
		fmt.Println(buildinfo.Version)
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Error("stopped", "error", err)
		os.Exit(1)
	}
}

func dataDir() string { return env("MYVM_DATA", "/var/lib/myvm") }

func proxySocket() string { return env("MYVM_PROXY_SOCKET", "/run/myvm/docker.sock") }

func proxy(ctx context.Context, log *slog.Logger) error {
	mode, err := dockerproxy.ParseMode(os.Getenv("MYVM_MODE"))
	if err != nil {
		return err
	}
	listener, err := listen(proxySocket())
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           dockerproxy.New(dockerproxy.SocketTransport(env("MYVM_DOCKER_SOCKET", "/var/run/docker.sock")), mode, log),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	go func() {
		<-ctx.Done()
		grace, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if server.Shutdown(grace) != nil {
			server.Close() // open log streams never end by themselves
		}
	}()
	log.Info("guarding Docker", "mode", string(mode), "version", buildinfo.Version)
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// listen opens the proxy socket. Any user may connect to it: the folder it lives in is a
// volume that is mounted only into the proxy and the agent.
func listen(path string) (net.Listener, error) {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&fs.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(path, 0o666)
}

func report(ctx context.Context, log *slog.Logger) error {
	mode, err := dockerproxy.ParseMode(os.Getenv("MYVM_MODE"))
	if err != nil {
		return err
	}
	link, err := agent.NewLink(os.Getenv("MYVM_HUB"))
	if err != nil {
		return err
	}
	link.Token = os.Getenv("MYVM_TOKEN")
	if file := os.Getenv("MYVM_TOKEN_FILE"); file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		link.Token = strings.TrimSpace(string(b))
	}
	link.Name = os.Getenv("MYVM_NAME")
	link.Dir = dataDir()
	link.Log = log
	spool, err := agent.OpenSpool(filepath.Join(link.Dir, "records"), log)
	if err != nil {
		return fmt.Errorf("the data folder must be writable: %w", err)
	}
	defer spool.Close()
	client := docker.NewClient(dockerproxy.SocketTransport(proxySocket()))
	collector := agent.NewCollector(client, env("MYVM_DISK", link.Dir), spool.Add, log)
	watcher := agent.NewWatcher(client, func(s agent.Stop) { spool.Add(collector.StopRecord(s)) }, log)
	watcher.Changed = collector.Soon
	link.Spool, link.Latest, link.News = spool, collector.Latest, collector.News()
	link.Follow = func(ctx context.Context, f wire.Follow, send func(wire.Lines) error) {
		agent.Follow(ctx, client, f, send)
	}
	ssh := env("MYVM_SSH", "host:22")
	if _, err := agent.SSHAddress(ssh); err != nil && mode == dockerproxy.Terminal {
		return err
	}
	link.Access = agent.NewAccess(link.Dir, string(mode), log)
	desk := &agent.Desk{Access: link.Access, Docker: client, Watcher: watcher, Changed: collector.Soon, Log: log,
		Relay: agent.NewRelay(link.Access, ssh, link.Relay, log)}
	link.Answer = desk.Answer
	link.Hello = wire.Hello{Protocol: wire.Protocol, Version: buildinfo.Version, Mode: string(mode), Note: os.Getenv("MYVM_NOTE")}

	var tasks sync.WaitGroup
	defer tasks.Wait()
	tasks.Go(func() { _ = collector.Run(ctx) })
	tasks.Go(func() { _ = watcher.Run(ctx) })
	return link.Run(ctx)
}

func watch(ctx context.Context, log *slog.Logger) error {
	var mu sync.Mutex
	out := json.NewEncoder(os.Stdout)
	report := func(s agent.Stop) {
		mu.Lock()
		defer mu.Unlock()
		if err := out.Encode(s); err != nil {
			log.Error("could not print a record", "error", err)
		}
	}
	client := docker.NewClient(dockerproxy.SocketTransport(proxySocket()))
	return agent.NewWatcher(client, report, log).Run(ctx)
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
