// Package deploy holds the Compose files of an installation, and makes a new one.
package deploy

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"myvm/internal/buildinfo"
	"myvm/internal/secret"
)

//go:embed compose.yml
var compose string

//go:embed agent.yml
var agent string

func render(file string) string {
	return strings.ReplaceAll(file, "image: IMAGES/", "image: "+buildinfo.Images+"/")
}

// Agent is the Compose file for the other VMs.
func Agent() string { return render(agent) }

// Init writes compose.yml and .env into dir. An existing .env is never touched: without its
// key and passwords the data of that installation is lost.
func Init(dir, address, tunnelToken string) (made bool, err error) {
	env := filepath.Join(dir, ".env")
	_, err = os.Lstat(env)
	if made = errors.Is(err, fs.ErrNotExist); err != nil && !made {
		return false, err
	}
	if made {
		u, err := url.Parse(address)
		local := err == nil && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
		if err != nil || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || (u.Scheme != "https" && !local) {
			return false, errors.New("give the address of the web app, for example: init https://myvm.example.com")
		}
		if strings.ContainsAny(tunnelToken, " \t\r\n'\"$#") {
			return false, errors.New("TUNNEL_TOKEN does not look like a token")
		}
		if err := create(env, settings(u.Scheme+"://"+u.Host, tunnelToken)); err != nil {
			return false, err
		}
	}
	return made, os.WriteFile(filepath.Join(dir, "compose.yml"), []byte(render(compose)), 0o644)
}

func create(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

func settings(address, tunnelToken string) string {
	profile := ""
	if tunnelToken != "" {
		profile = "tunnel"
	}
	return fmt.Sprintf(`# Keep this file safe and make a backup of it. It holds every secret of this installation.

# The address of the web app.
MYVM_PUBLIC_URL=%s

# The name of this VM on the page. It is fixed once the VM is registered.
MYVM_NAME=vm-1

# What may be opened on this VM with a code from your authenticator app, besides looking:
# monitor (nothing), control (start, stop and restart containers) or terminal (also SSH).
MYVM_MODE=monitor

# "tunnel" starts the Cloudflare Tunnel of this token. Leave both empty when you already run
# cloudflared, and connect it with: docker network connect myvm-web <its container>
COMPOSE_PROFILES=%s
TUNNEL_TOKEN=%s

# "latest", or one release such as 1.0.0.
MYVM_VERSION=latest

# Made at random. Changing them breaks this installation.
MYVM_KEY=%s
MYVM_DB_ADMIN_PASSWORD=%s
MYVM_DB_PASSWORD=%s
MYVM_LOCAL_AGENT_TOKEN=%s
`, address, profile, tunnelToken, secret.NewToken(), secret.NewToken(), secret.NewToken(), secret.NewToken())
}
