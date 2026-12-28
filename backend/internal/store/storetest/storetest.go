//go:build db

// Package storetest gives each test its own empty database. The server comes from
// MYVM_TEST_DB, for example postgres://postgres:secret@127.0.0.1:5432/postgres. Run these
// tests with lab/lab.sh db.
package storetest

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"myvm/internal/secret"
	"myvm/internal/store"
)

const appPassword = "app password with 'quotes' and %"

// New returns a store that works with the restricted account, and the admin address.
func New(t *testing.T) (*store.Store, string) {
	t.Helper()
	t.Parallel()
	root := os.Getenv("MYVM_TEST_DB")
	if root == "" {
		t.Fatal("MYVM_TEST_DB is not set")
	}
	name := "t_" + strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(secret.NewToken()[:12]))
	server, err := sql.Open("pgx", root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := server.Exec(`DROP DATABASE ` + name + ` WITH (FORCE)`); err != nil {
			t.Error(err)
		}
		server.Close()
	})
	u, err := url.Parse(root)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	admin := u.String()
	if err := store.Migrate(context.Background(), admin, appPassword); err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword("myvm_app", appPassword)
	s, err := store.Open(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, admin
}

// AppURL returns the address of the same database for the restricted account.
func AppURL(admin string) string {
	u, _ := url.Parse(admin)
	u.User = url.UserPassword("myvm_app", appPassword)
	return u.String()
}

// AppPassword is the password that New gives to the restricted account.
func AppPassword() string { return appPassword }
