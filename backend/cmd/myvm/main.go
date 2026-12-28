// Command myvm is the MyVM server, and the commands an admin runs on the server itself.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"myvm/deploy"
	"myvm/internal/buildinfo"
	"myvm/internal/config"
	"myvm/internal/hub"
	"myvm/internal/secret"
	"myvm/internal/store"
)

const usage = `usage: myvm <command>

  init <address>        make compose.yml and .env in the folder /out, or in this folder
  setup                 create the admin account
  reset-password        change the password, and log out everywhere
  reset-username        change the username, and log out everywhere
  reset-authenticator   connect a new authenticator app, and log out everywhere
  unban <address>       unblock an IP address, or "all"
  agent list            list the VMs
  agent revoke <name>   disconnect a VM and refuse it from now on

  serve                 run the server
  migrate               prepare the database
  health                check the running server
  version               print the version`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "myvm:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	word := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	switch cmd := word(0); {
	case cmd == "init" && len(args) <= 2:
		return initialize(word(1))
	case cmd == "serve" && len(args) == 1:
		return serve(ctx)
	case cmd == "migrate" && len(args) == 1:
		c, err := config.LoadMigrate(os.Getenv)
		if err != nil {
			return err
		}
		return retry(ctx, func() error { return store.Migrate(ctx, c.AdminURL, c.AppPassword) })
	case cmd == "health" && len(args) == 1:
		return healthy(ctx)
	case cmd == "version" && len(args) == 1:
		fmt.Println(buildinfo.Version)
		return nil
	case cmd == "setup" && len(args) == 1:
		return withStore(ctx, setup)
	case (cmd == "reset-password" || cmd == "reset-username" || cmd == "reset-authenticator") && len(args) == 1:
		return withStore(ctx, func(ctx context.Context, t *tools) error { return reset(ctx, t, cmd) })
	case cmd == "unban" && len(args) == 2:
		return withStore(ctx, func(ctx context.Context, t *tools) error { return unban(ctx, t, args[1]) })
	case cmd == "agent" && word(1) == "list" && len(args) == 2:
		return withStore(ctx, listAgents)
	case cmd == "agent" && word(1) == "revoke" && len(args) == 3:
		return withStore(ctx, func(ctx context.Context, t *tools) error { return revoke(ctx, t, args[2]) })
	}
	return errors.New("unknown command\n\n" + usage)
}

func initialize(address string) error {
	dir := "/out"
	if _, err := os.Stat(dir); err != nil {
		dir = "."
	}
	made, err := deploy.Init(dir, address, os.Getenv("TUNNEL_TOKEN"))
	if err != nil {
		return err
	}
	if !made {
		fmt.Println("Wrote a new compose.yml and kept the existing .env.\n\nStart it with: docker compose up -d")
		return nil
	}
	fmt.Println(`Made compose.yml and .env. Make a backup of .env: it holds every secret.

Next:
  docker compose up -d
  docker compose exec backend myvm setup`)
	return nil
}

func serve(ctx context.Context) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := config.LoadHub(os.Getenv)
	if err != nil {
		return fmt.Errorf("settings are not complete:\n%w", err)
	}
	box, err := secret.NewBox(cfg.Key)
	if err != nil {
		return fmt.Errorf("MYVM_KEY: %w", err)
	}
	var s *store.Store
	if err := retry(ctx, func() (err error) { s, err = store.Open(ctx, cfg.DatabaseURL); return }); err != nil {
		return err
	}
	defer s.Close()
	return hub.New(cfg, s, box, log).Run(ctx)
}

// retry waits for a database that is still starting.
func retry(ctx context.Context, do func() error) error {
	var err error
	for range 30 {
		if err = do(); err == nil {
			return nil
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

func healthy(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for _, name := range [][2]string{{"MYVM_WEB_ADDR", ":8080"}, {"MYVM_AGENT_ADDR", ":8081"}} {
		addr := os.Getenv(name[0])
		if addr == "" {
			addr = name[1]
		}
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/healthz", nil)
		if err != nil {
			return err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("port %s: %s", port, b)
		}
	}
	return nil
}
