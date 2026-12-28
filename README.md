# MyVM

Watch several VMs from one page, on your phone or your computer, without opening a port or
showing the address of any of them. You host it yourself.

- CPU, memory and storage of every VM, with history
- Every container, image and network, and live logs
- Why a container stopped, with its last log lines, even after the container is gone
- Alerts by Telegram or webhook
- Start, stop and restart containers, with a code from your authenticator app for each VM
- A terminal on the VM: SSH in the browser, with a private key that never leaves it

It needs no Prometheus and no Grafana, but can give its numbers to Prometheus.

## What you need

- A VM with Docker 26 or newer and the Compose plugin
- A domain on Cloudflare
- An authenticator app

## Install

**1. Make a tunnel.** In the [Cloudflare dashboard](https://one.dash.cloudflare.com), create a
tunnel and copy its token. Give it one public hostname, for example `myvm.example.com`, with
the service `http://myvm-frontend:8080`.

**2. Start MyVM** on the VM that will host the web app:

```sh
mkdir -p ~/myvm && cd ~/myvm
docker run --rm -u "$(id -u):$(id -g)" -v "$PWD:/out" -e TUNNEL_TOKEN='paste the token' \
  ghcr.io/raflyherdianto/myvm-backend:latest init https://myvm.example.com
docker compose up -d
docker compose exec backend myvm setup
```

To give this VM another name than `vm-1`, change `MYVM_NAME` in `.env` before `up -d`.

The last command asks for a username and a password, and shows a QR code for your
authenticator app. Then open `https://myvm.example.com`.

`init` makes `compose.yml` and `.env`. Keep a copy of `.env` in a safe place: it holds the key
that protects your data.

**3. Add your other VMs** on the page: choose *Add a VM* and paste the command it shows into
that VM. A VM only connects outward, so its firewall can stay closed.

If Docker answers `permission denied`, your user may not use it. Put `sudo` in front of every
`docker` command here.

**On your phone,** open the page and choose *Install app* or *Add to Home screen* in the menu of
the browser. MyVM then opens like an app.

### You already run cloudflared

Leave `TUNNEL_TOKEN` out of the command, and connect your own container after `up -d`:

```sh
docker network connect myvm-web <your cloudflared container>
```

This lasts until that container is made again. To keep it, add the network to the Compose file
of your cloudflared:

```yaml
services:
  cloudflared:
    networks: [default, myvm-web] # and the networks it already has
networks:
  myvm-web: { external: true }
```

Add nothing else to that network. MyVM believes what it says about visitors' addresses, and
blocks failed logins by address.

If cloudflared runs on the VM itself and not in a container, put this in
`compose.override.yml` and use the service `http://127.0.0.1:8080`:

```yaml
services:
  frontend:
    ports: ["127.0.0.1:8080:8080"]
```

## Start and stop containers from the page

MyVM can only look, until you allow more on the VM itself.

- On the VM that hosts MyVM: set `MYVM_MODE=control` in `.env`, then run
  `docker compose up -d` and `docker exec -it myvm-agent agent new-qr`.
- On another VM: choose *Control* when you add it. The page shows the QR code once.

Every VM has its own code, and access closes after 30 minutes. Cloudflare Tunnel, databases
and MyVM itself cannot be stopped from the page. Protect others with the label
`myvm.protect=true`.

## Open a terminal from the page

Do the same with `MYVM_MODE=terminal`, which also allows control. Opening the terminal then
takes the code of the VM, a user on the VM, and the private key that you use for SSH anyway.
A PuTTY key (`.ppk`) has to be exported as an OpenSSH key first.

The page reads the key in the browser and runs SSH there. MyVM only passes on the encrypted
connection. The first time, compare the fingerprint that the page shows. When it is another
one later, the page stops and warns you.

The agent reaches the SSH server of its own VM and nothing else. When it does not answer:

- The server listens on another port: set `MYVM_SSH=host:2222` in `.env`.
- The firewall accepts SSH from certain addresses only: let the Docker networks in too, for
  example with `sudo ufw allow from 172.16.0.0/12 to any port 22 proto tcp`.

## Everyday commands

The page *Guide* in MyVM shows these commands ready to copy, with the steps for someone who never
used a terminal.

| On | Command | What it does |
|---|---|---|
| any VM | `docker compose pull && docker compose up -d` | Update |
| any VM | `docker exec -it myvm-agent agent new-qr` | New code for this VM, and close all open access |
| the host of MyVM | `docker compose exec backend myvm reset-password` | New password |
| the host of MyVM | `docker compose exec backend myvm reset-authenticator` | New authenticator app |
| the host of MyVM | `docker compose exec backend myvm unban all` | Unblock every address |
| the host of MyVM | `docker compose exec backend myvm agent revoke <name>` | Disconnect a VM |

MyVM follows the newest images. To stay on one release instead, set `MYVM_VERSION=1.1.0` in the
`.env` next to `compose.yml`, on every VM, and update again.

## Back up and restore

In the folder of MyVM, on the VM that hosts it:

```sh
docker compose exec -T db pg_dump -U myvm --clean --if-exists myvm > myvm.sql
```

Keep `myvm.sql` together with `.env`. One is of no use without the other. To restore, also on
another VM, put both and `compose.yml` in a folder and run:

```sh
docker compose stop backend
docker compose run --rm migrate
docker compose exec -T db psql -q -v ON_ERROR_STOP=1 -U myvm myvm < myvm.sql
docker compose up -d
```

## How it stays safe

- No VM has an open port. The hub cannot reach a VM; each agent connects to the hub.
- Only a small proxy without a network sees the Docker socket. It passes on a short list of
  requests, and can never create or remove a container or run a command in one.
- The agent on the VM checks the code and the 30 minutes, not the web app. A terminal is cut
  off when they are over. What you type in it is not recorded.
- Containers run without root (except that proxy and the start of the database), without
  extra rights and with a read-only file system.

Whoever controls the VM that hosts MyVM can act on another VM while you have it open. The
limits set on that VM still hold.

Found a security problem? [SECURITY.md](SECURITY.md) says how to report it.

## Develop

```sh
cd backend && go test ./...          # Go 1.27
cd frontend && npm ci && npm run dev:demo   # Node 26, with sample data
```

`backend/build.sh` also builds the SSH client for the browser, which the web app needs when it
does not run with sample data.

The folder `backend/lab` holds two pretend VMs for the tests that need a real Docker. A push to
`main` tests everything and publishes the images as `latest`; a tag such as `v1.0.0` publishes
that release.

## License

[AGPL-3.0](LICENSE)
