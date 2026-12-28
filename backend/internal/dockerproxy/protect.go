package dockerproxy

import (
	"errors"
	"fmt"
	"strings"
)

// Mode is the highest access allowed on this VM. It is read from the VM's own settings, so
// the web app cannot raise it.
type Mode string

const (
	Monitor  Mode = "monitor"
	Control  Mode = "control"
	Terminal Mode = "terminal"
)

func ParseMode(s string) (Mode, error) {
	switch m := Mode(s); m {
	case "":
		return Monitor, nil
	case Monitor, Control, Terminal:
		return m, nil
	}
	return "", fmt.Errorf("unknown mode %q: use monitor, control or terminal", s)
}

// Protection says why a container cannot be stopped from MyVM.
type Protection string

const (
	None     Protection = ""
	MyVM     Protection = "myvm"
	Agent    Protection = "agent" // the agent and this proxy: a restart would cut MyVM off
	Tunnel   Protection = "tunnel"
	Database Protection = "database"
	Owner    Protection = "owner" // label set on the VM
)

const (
	roleLabel    = "myvm.role"
	protectLabel = "myvm.protect"
)

var protectedImages = map[string]Protection{
	"myvm-agent":    Agent,
	"myvm-backend":  MyVM,
	"myvm-frontend": MyVM,
	"cloudflared":   Tunnel,
}

func init() {
	for _, name := range []string{
		"postgres", "postgresql", "postgis", "pgvector", "timescaledb", "timescaledb-ha",
		"mysql", "mysql-server", "percona", "percona-server", "mariadb", "mariadb-galera",
		"mongo", "mongodb", "mongodb-community-server", "percona-server-mongodb",
		"redis", "redis-stack", "redis-stack-server", "valkey", "keydb",
	} {
		protectedImages[name] = Database
	}
}

// databaseEnv lists variables that the official database images set. Images built from them
// inherit the variables, so a renamed or custom database is still recognised.
var databaseEnv = []string{
	"PG_MAJOR=", "MYSQL_MAJOR=", "MARIADB_VERSION=", "MONGO_MAJOR=", "MONGO_VERSION=",
	"REDIS_VERSION=", "REDIS_DOWNLOAD_URL=", "VALKEY_VERSION=", "VALKEY_DOWNLOAD_URL=",
}

func classify(image string, labels map[string]string, env []string) Protection {
	switch labels[roleLabel] {
	case "":
	case "agent", "docker-proxy":
		return Agent
	default:
		return MyVM
	}
	if p := protectedImages[imageName(image)]; p != None {
		return p
	}
	for _, v := range env {
		for _, prefix := range databaseEnv {
			if strings.HasPrefix(v, prefix) {
				return Database
			}
		}
	}
	if labels[protectLabel] == "true" {
		return Owner
	}
	return None
}

// imageName returns the last part of an image reference, without registry, tag or digest.
func imageName(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	ref = ref[strings.LastIndex(ref, "/")+1:]
	name, _, _ := strings.Cut(ref, ":")
	return name
}

var (
	// ErrMode is also the text of the answer, so that the agent can tell the two apart.
	ErrMode      = errors.New("this VM only allows monitoring")
	errProtected = errors.New("this container is protected")
)

func permit(mode Mode, action endpoint, prot Protection) error {
	if mode != Control && mode != Terminal {
		return ErrMode
	}
	switch {
	case action == start:
		return nil
	case action == restart && prot != Agent:
		return nil
	case action == stop && prot == None:
		return nil
	}
	return errProtected
}
