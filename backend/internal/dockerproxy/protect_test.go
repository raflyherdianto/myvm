package dockerproxy

import "testing"

func TestClassifyFindsProtectedContainers(t *testing.T) {
	cases := []struct {
		name   string
		image  string
		labels map[string]string
		env    []string
		want   Protection
	}{
		{"official postgres", "postgres:17", nil, nil, Database},
		{"no tag", "postgres", nil, nil, Database},
		{"digest", "postgres@sha256:" + id, nil, nil, Database},
		{"tag and digest", "docker.io/library/mysql:8.0@sha256:" + id, nil, nil, Database},
		{"registry with a port", "registry.local:5000/team/mariadb", nil, nil, Database},
		{"mongo", "mongo:8", nil, nil, Database},
		{"redis", "redis:8-alpine", nil, nil, Database},
		{"valkey", "valkey/valkey:9", nil, nil, Database},
		{"postgis", "postgis/postgis:18-3.6", nil, nil, Database},
		{"custom image built from postgres", "shop-db:latest", nil, []string{"PATH=/bin", "PG_MAJOR=17"}, Database},
		{"image given by id, built from mysql", id, nil, []string{"MYSQL_MAJOR=8.0"}, Database},
		{"cloudflared", "cloudflare/cloudflared:2026.12.0", nil, nil, Tunnel},
		{"hub", "ghcr.io/someone/myvm-backend:1", nil, nil, MyVM},
		{"frontend", "ghcr.io/someone/myvm-frontend:1", nil, nil, MyVM},
		{"agent", "ghcr.io/someone/myvm-agent:1", nil, nil, Agent},
		{"renamed agent image", "mirror/x:1", map[string]string{"myvm.role": "docker-proxy"}, nil, Agent},
		{"MyVM database keeps the MyVM reason", "postgres:19", map[string]string{"myvm.role": "database"}, nil, MyVM},
		{"owner's label", "shop-api:1", map[string]string{"myvm.protect": "true"}, nil, Owner},
		{"label cannot remove protection", "postgres:17", map[string]string{"myvm.protect": "false"}, nil, Database},

		{"ordinary app", "shop-api:1", nil, []string{"DATABASE_URL=postgres://x"}, None},
		{"database tool", "prometheuscommunity/postgres-exporter", nil, nil, None},
		{"database web UI", "mongo-express:1", nil, nil, None},
		{"database word in the path only", "mysql/shop:1", nil, nil, None},
		{"empty", "", nil, nil, None},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classify(c.image, c.labels, c.env); got != c.want {
				t.Errorf("classify(%q) = %q, want %q", c.image, got, c.want)
			}
		})
	}
}

func TestPermitFollowsModeAndProtection(t *testing.T) {
	cases := []struct {
		mode Mode
		act  endpoint
		prot Protection
		want bool
	}{
		{Monitor, start, None, false},
		{Monitor, stop, None, false},
		{Monitor, restart, None, false},
		{Control, start, None, true},
		{Control, stop, None, true},
		{Control, restart, None, true},
		{Terminal, stop, None, true},

		{Control, stop, Database, false},
		{Control, stop, Tunnel, false},
		{Control, stop, MyVM, false},
		{Control, stop, Agent, false},
		{Control, stop, Owner, false},
		{Terminal, stop, Database, false},

		{Control, restart, Database, true},
		{Control, restart, Tunnel, true},
		{Control, restart, MyVM, true},
		{Control, restart, Owner, true},
		{Control, restart, Agent, false},

		{Control, start, Database, true},
		{Mode("root"), start, None, false},
		{Mode(""), stop, None, false},
	}
	for _, c := range cases {
		if got := permit(c.mode, c.act, c.prot) == nil; got != c.want {
			t.Errorf("permit(%q, %q, %q) = %v, want %v", c.mode, c.act, c.prot, got, c.want)
		}
	}
}

func TestParseModeDefaultsToMonitor(t *testing.T) {
	for in, want := range map[string]Mode{"": Monitor, "monitor": Monitor, "control": Control, "terminal": Terminal} {
		got, err := ParseMode(in)
		if err != nil || got != want {
			t.Errorf("ParseMode(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseMode("Control "); err == nil {
		t.Error("a misspelled mode must stop the proxy, not fall back to something")
	}
}
