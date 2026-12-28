package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"myvm/internal/auth"
	"myvm/internal/config"
	"myvm/internal/secret"
	"myvm/internal/store"
	"myvm/internal/termqr"
	"myvm/internal/totp"
)

// tools is what the admin commands work with.
type tools struct {
	store *store.Store
	box   *secret.Box
	in    *bufio.Reader
}

func withStore(ctx context.Context, do func(context.Context, *tools) error) error {
	cfg, err := config.LoadHub(os.Getenv)
	if err != nil {
		return err
	}
	box, err := secret.NewBox(cfg.Key)
	if err != nil {
		return fmt.Errorf("MYVM_KEY: %w", err)
	}
	s, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer s.Close()
	return do(ctx, &tools{store: s, box: box, in: bufio.NewReader(os.Stdin)})
}

func (t *tools) ask(question string) (string, error) {
	fmt.Print(question)
	line, err := t.in.ReadString('\n')
	if err != nil && line == "" {
		return "", errors.New("no answer: run this command in a terminal, with docker exec -it")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// askHidden does not show what is typed.
func (t *tools) askHidden(question string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return t.ask(question)
	}
	fmt.Print(question)
	b, err := term.ReadPassword(fd)
	fmt.Println()
	return string(b), err
}

func (t *tools) username() (string, error) {
	for {
		name, err := t.ask("Username: ")
		if err != nil {
			return "", err
		}
		if name = strings.TrimSpace(name); name != "" && len(name) <= 100 {
			return name, nil
		}
		fmt.Println("Type a username.")
	}
}

func (t *tools) password(username string) (string, error) {
	for {
		pass, err := t.askHidden("New password (at least 12 characters): ")
		if err != nil {
			return "", err
		}
		if err := auth.CheckNewPassword(username, pass); err != nil {
			fmt.Printf("Not this one: %v.\n", err)
			continue
		}
		again, err := t.askHidden("Same password again: ")
		if err != nil {
			return "", err
		}
		if pass == again {
			return auth.HashPassword(pass), nil
		}
		fmt.Println("The two passwords are different. Try again.")
	}
}

// authenticator shows a QR code and waits until the app proves that it works.
func (t *tools) authenticator() ([]byte, int64, error) {
	key := totp.NewSecret()
	fmt.Println("\nScan this with your authenticator app:")
	if err := termqr.Print(os.Stdout, totp.URI(key, "login")); err != nil {
		return nil, 0, err
	}
	fmt.Printf("Or type this key into the app: %s\n\n", totp.Text(key))
	for {
		code, err := t.ask("6-digit code from the app: ")
		if err != nil {
			return nil, 0, err
		}
		if step, ok := totp.Check(key, strings.ReplaceAll(code, " ", ""), time.Now(), 0); ok {
			return t.box.Seal(key, auth.TOTPPurpose), step, nil
		}
		fmt.Println("That code is not right. Check that the clock of your phone is set automatically, then try the next code.")
	}
}

func setup(ctx context.Context, t *tools) error {
	if _, err := t.store.Admin(ctx); err == nil {
		return errors.New("an admin already exists. Use reset-password, reset-username or reset-authenticator")
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	var a store.Admin
	var err error
	if a.Username, err = t.username(); err != nil {
		return err
	}
	if a.PasswordHash, err = t.password(a.Username); err != nil {
		return err
	}
	if a.TOTPSecret, a.TOTPStep, err = t.authenticator(); err != nil {
		return err
	}
	if err := t.store.CreateAdmin(ctx, a); err != nil {
		return err
	}
	fmt.Println("\nDone. You can log in now.")
	return nil
}

func reset(ctx context.Context, t *tools, what string) error {
	a, err := t.store.Admin(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return errors.New("there is no admin yet. Run setup first")
	} else if err != nil {
		return err
	}
	switch what {
	case "reset-username":
		a.Username, err = t.username()
	case "reset-password":
		a.PasswordHash, err = t.password(a.Username)
	case "reset-authenticator":
		a.TOTPSecret, a.TOTPStep, err = t.authenticator()
	}
	if err != nil {
		return err
	}
	if err := t.store.ReplaceAdmin(ctx, a); err != nil {
		return err
	}
	if err := t.store.Record(ctx, store.AuditEntry{Action: what, Device: "Server command", OK: true}); err != nil {
		return err
	}
	fmt.Println("\nDone. Every device was logged out.")
	return nil
}

func unban(ctx context.Context, t *tools, what string) error {
	if what == "all" {
		n, err := t.store.ClearBlocks(ctx)
		if err == nil {
			fmt.Printf("Done. %d removed.\n", n)
		}
		return err
	}
	ip, err := netip.ParseAddr(what)
	if err != nil {
		return fmt.Errorf("%q is not an IP address", what)
	}
	err = t.store.ClearBlock(ctx, auth.SourceForIP(ip))
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%s is not blocked", ip)
	} else if err == nil {
		fmt.Printf("Done. %s can log in again.\n", ip)
	}
	return err
}

func listAgents(ctx context.Context, t *tools) error {
	vms, err := t.store.VMs(ctx)
	if err != nil {
		return err
	}
	for _, v := range vms {
		fmt.Printf("%-24s %-9s last seen %s\n", v.Name, v.Ceiling, v.LastSeen.Format(time.DateTime))
	}
	if len(vms) == 0 {
		fmt.Println("No VM yet.")
	}
	return nil
}

func revoke(ctx context.Context, t *tools, name string) error {
	err := t.store.RevokeVM(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no VM called %q", name)
	} else if err != nil {
		return err
	}
	if err := t.store.Record(ctx, store.AuditEntry{Action: "vm-revoked", Subject: name, VM: &name, Device: "Server command", OK: true}); err != nil {
		return err
	}
	fmt.Printf("Done. %s is cut off within half a minute.\n", name)
	return nil
}
