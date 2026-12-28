package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func from(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func valid(t *testing.T) map[string]string {
	key := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(key, []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"MYVM_DB_URL": "postgres://myvm_app@postgres:5432/myvm", "MYVM_DB_PASSWORD": "p@ss/word",
		"MYVM_KEY_FILE": key, "MYVM_PUBLIC_URL": "https://myvm.example.com/",
	}
}

func TestHubReadsSettingsAndSecretFiles(t *testing.T) {
	c, err := LoadHub(from(valid(t)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Key != strings.Repeat("k", 40) || c.Origin != "https://myvm.example.com" || c.AgentURL != "wss://myvm.example.com" || c.WebAddr != ":8080" || c.AgentAddr != ":8081" {
		t.Errorf("%+v", c)
	}
	if c.DatabaseURL != "postgres://myvm_app:p%40ss%2Fword@postgres:5432/myvm" {
		t.Errorf("database url = %s", c.DatabaseURL)
	}
}

func TestHubListsEveryMissingSetting(t *testing.T) {
	_, err := LoadHub(from(nil))
	if err == nil {
		t.Fatal("started without settings")
	}
	for _, name := range []string{"MYVM_DB_URL", "MYVM_DB_PASSWORD", "MYVM_KEY", "MYVM_PUBLIC_URL"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%s is not mentioned in: %v", name, err)
		}
	}
}

func TestAShortKeyIsListedWithTheOtherProblems(t *testing.T) {
	_, err := LoadHub(from(map[string]string{"MYVM_KEY": "short"}))
	if err == nil || !strings.Contains(err.Error(), "MYVM_KEY: must have") || !strings.Contains(err.Error(), "MYVM_DB_URL") {
		t.Errorf("%v", err)
	}
}

func TestHubRefusesUnsafeOrBrokenValues(t *testing.T) {
	for name, change := range map[string][2]string{
		"plain http on the internet": {"MYVM_PUBLIC_URL", "http://myvm.example.com"},
		"address with a path":        {"MYVM_PUBLIC_URL", "https://example.com/myvm"},
		"not an address":             {"MYVM_PUBLIC_URL", "myvm.example.com"},
		"agent address without wss":  {"MYVM_AGENT_URL", "ws://agent.example.com"},
		"secret given twice":         {"MYVM_KEY", "x"},
		"short agent token":          {"MYVM_LOCAL_AGENT_TOKEN", "x"},
	} {
		m := valid(t)
		m[change[0]] = change[1]
		if _, err := LoadHub(from(m)); err == nil {
			t.Errorf("%s was accepted", name)
		} else if strings.Contains(err.Error(), "p@ss") {
			t.Errorf("%s: the error shows a password: %v", name, err)
		}
	}
	m := valid(t)
	m["MYVM_PUBLIC_URL"] = "http://127.0.0.1:5173"
	if _, err := LoadHub(from(m)); err != nil {
		t.Errorf("local development must work without https: %v", err)
	}
}
