// Package config reads settings from the environment. Every secret can also come from a file
// named by the same variable with _FILE added, which is how Docker secrets arrive.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

type Hub struct {
	DatabaseURL string
	Key         string
	Origin      string // address of the web app, without a trailing slash
	AgentURL    string // public address for agents on other VMs, by default the same host
	WebAddr     string
	AgentAddr   string

	// TrustedProxies may tell the hub the visitor's address: host names, addresses or ranges.
	TrustedProxies []string
	// LocalAgentToken lets the agent on the same VM register by itself.
	LocalAgentToken string
	// MetricsToken turns on /metrics for Prometheus. Empty means off.
	MetricsToken string
}

type Migrate struct {
	AdminURL    string
	AppPassword string
}

type source struct {
	get  func(string) string
	errs []error
}

func (s *source) fail(name, format string, a ...any) {
	s.errs = append(s.errs, fmt.Errorf(name+": "+format, a...))
}

func (s *source) text(name, fallback string) string {
	if v := s.get(name); v != "" {
		return v
	}
	return fallback
}

func (s *source) required(name string) string {
	v := s.get(name)
	if v == "" {
		s.fail(name, "is not set")
	}
	return v
}

func (s *source) secret(name string, needed bool) string {
	v, file := s.get(name), s.get(name+"_FILE")
	switch {
	case v != "" && file != "":
		s.fail(name, "is set twice, directly and with _FILE")
		return ""
	case file != "":
		b, err := os.ReadFile(file)
		if err != nil {
			s.fail(name+"_FILE", "%v", err)
			return ""
		}
		v = strings.TrimRight(string(b), "\r\n")
	}
	if v == "" && needed {
		s.fail(name, "is not set")
	}
	return v
}

func (s *source) database(name, password string) string {
	raw := s.required(name)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || u.User == nil {
		s.fail(name, "must look like postgres://user@host:5432/database")
		return ""
	}
	u.User = url.UserPassword(u.User.Username(), password)
	return u.String()
}

func (s *source) address(name, raw, secure, plain string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || (u.Scheme != secure && u.Scheme != plain) {
		s.fail(name, "must look like %s://name.example.com", secure)
		return ""
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == plain && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		s.fail(name, "must use %s", secure)
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func LoadHub(get func(string) string) (Hub, error) {
	s := &source{get: get}
	h := Hub{
		DatabaseURL:     s.database("MYVM_DB_URL", s.secret("MYVM_DB_PASSWORD", true)),
		Key:             s.secret("MYVM_KEY", true),
		Origin:          s.address("MYVM_PUBLIC_URL", s.required("MYVM_PUBLIC_URL"), "https", "http"),
		AgentURL:        s.address("MYVM_AGENT_URL", s.get("MYVM_AGENT_URL"), "wss", "ws"),
		WebAddr:         s.text("MYVM_WEB_ADDR", ":8080"),
		AgentAddr:       s.text("MYVM_AGENT_ADDR", ":8081"),
		TrustedProxies:  strings.Fields(strings.ReplaceAll(s.get("MYVM_TRUSTED_PROXIES"), ",", " ")),
		LocalAgentToken: s.secret("MYVM_LOCAL_AGENT_TOKEN", false),
		MetricsToken:    s.secret("MYVM_METRICS_TOKEN", false),
	}
	if h.AgentURL == "" {
		h.AgentURL = strings.Replace(h.Origin, "http", "ws", 1)
	}
	for name, v := range map[string]string{"MYVM_KEY": h.Key, "MYVM_LOCAL_AGENT_TOKEN": h.LocalAgentToken, "MYVM_METRICS_TOKEN": h.MetricsToken} {
		if v != "" && len(v) < 32 {
			s.fail(name, "must have at least 32 characters")
		}
	}
	return h, errors.Join(s.errs...)
}

func LoadMigrate(get func(string) string) (Migrate, error) {
	s := &source{get: get}
	m := Migrate{
		AdminURL:    s.database("MYVM_DB_ADMIN_URL", s.secret("MYVM_DB_ADMIN_PASSWORD", true)),
		AppPassword: s.secret("MYVM_DB_PASSWORD", true),
	}
	return m, errors.Join(s.errs...)
}
