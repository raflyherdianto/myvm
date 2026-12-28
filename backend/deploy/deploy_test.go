package deploy

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"myvm/internal/config"
)

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInitMakesAnInstallationThatStarts(t *testing.T) {
	dir := t.TempDir()
	if made, err := Init(dir, "https://myvm.example.com/", "eyJhIjoi"); err != nil || !made {
		t.Fatal(made, err)
	}
	set := map[string]string{"MYVM_DB_URL": "postgres://myvm_app@myvm-db:5432/myvm"}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^([A-Z_]+)=(.*)$`).FindAllStringSubmatch(read(t, dir, ".env"), -1) {
		set[m[1]] = m[2]
		if len(m[2]) > 32 && seen[m[2]] {
			t.Errorf("%s has the same secret as another setting", m[1])
		}
		seen[m[2]] = true
	}
	hub, err := config.LoadHub(func(k string) string { return set[k] })
	if err != nil || hub.Origin != "https://myvm.example.com" || hub.AgentURL != "wss://myvm.example.com" {
		t.Errorf("%+v %v", hub.Origin, err)
	}
	if set["COMPOSE_PROFILES"] != "tunnel" || set["TUNNEL_TOKEN"] != "eyJhIjoi" || set["MYVM_MODE"] != "monitor" {
		t.Error("the settings for the tunnel or the mode are wrong")
	}
	if s := read(t, dir, "compose.yml"); strings.Contains(s, "IMAGES") || !strings.Contains(s, "/myvm-backend:") {
		t.Error("compose.yml has no image names")
	}
}

func TestInitNeverReplacesTheSecrets(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(dir, "https://myvm.example.com", ""); err != nil {
		t.Fatal(err)
	}
	before := read(t, dir, ".env")
	if err := os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if made, err := Init(dir, "", ""); err != nil || made {
		t.Error(made, err)
	}
	if read(t, dir, ".env") != before {
		t.Error(".env was changed")
	}
	if read(t, dir, "compose.yml") == "old" {
		t.Error("compose.yml was not renewed")
	}
}

func TestInitRefusesUnsafeAddresses(t *testing.T) {
	for _, address := range []string{"", "myvm.example.com", "http://myvm.example.com", "https://example.com/myvm"} {
		dir := t.TempDir()
		if _, err := Init(dir, address, ""); err == nil {
			t.Errorf("%q was accepted", address)
		}
		if files, _ := os.ReadDir(dir); len(files) != 0 {
			t.Errorf("%q left files behind", address)
		}
	}
}
