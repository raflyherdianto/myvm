#!/usr/bin/env bash
# Starts, tests and removes the two pretend VMs. Run it on Linux or inside WSL.
set -euo pipefail
cd "$(dirname "$0")"

image=alpine:3.25
postgres=postgres:19-alpine
golang=golang:1.27.5 # only for the race check
min_free_gb=10
max_lab_mb=5120

# On WSL the disk file of Linux lives on C:, and Linux does not know how full C: is.
free_gb() {
  local disk
  disk=$(docker info --format '{{.DockerRootDir}}')
  [ -d /mnt/c/Windows ] && disk=/mnt/c
  df -BG --output=avail "$disk" | tail -1 | tr -dc 0-9
}

lab_mb() {
  local total=0 vm
  for vm in myvm-lab-vm1 myvm-lab-vm2; do
    total=$((total + $(docker exec "$vm" du -sm /var/lib/docker 2>/dev/null | cut -f1 || echo 0)))
  done
  echo "$total"
}

space() { echo "free: $(free_gb) GB, lab: $(lab_mb) MB"; }

check_space() {
  local free used
  free=$(free_gb)
  if [ "$free" -lt "$min_free_gb" ]; then
    echo "refused: only $free GB free, the lab needs at least $min_free_gb GB" >&2
    exit 1
  fi
  used=$(lab_mb)
  if [ "$used" -gt "$max_lab_mb" ]; then
    echo "refused: the lab already uses $used MB, the limit is $max_lab_mb MB" >&2
    exit 1
  fi
}

up() {
  check_space
  docker compose up -d --quiet-pull
  docker image inspect "$image" >/dev/null 2>&1 || docker pull -q "$image"
  local vm
  for vm in myvm-lab-vm1 myvm-lab-vm2; do
    for _ in $(seq 60); do
      docker exec "$vm" docker info >/dev/null 2>&1 && break
      sleep 0.5
    done
    docker exec "$vm" docker image inspect "$image" >/dev/null 2>&1 ||
      docker save "$image" | docker exec -i "$vm" docker load -q
  done
  space
}

# programs <vm> <name>...: copies programs from ../bin to the disk of a pretend VM. WSL can mix
# up the old and the new content of a replaced file on a Windows disk, which then crashes.
programs() {
  local vm=$1
  shift
  docker exec "$vm" sh -ec 'mkdir -p /programs; cd /programs
    for p; do cp "/lab/$p" "${p##*/}.new"; chmod 755 "${p##*/}.new"; mv -f "${p##*/}.new" "${p##*/}"; done' sh "$@"
}

# test [go test flags]: runs ../bin/lab.test inside one VM, by default the first.
run_tests() {
  check_space
  programs "myvm-lab-${VM:-vm1}" lab.test
  docker exec "myvm-lab-${VM:-vm1}" /programs/lab.test -test.v "$@"
  space
}

# db [go test flags]: runs the tests that need PostgreSQL, in the first VM.
run_db_tests() {
  check_space
  local in="docker exec myvm-lab-vm1"
  $in docker rm -f testdb >/dev/null 2>&1 || true
  # Speed matters more than safety here: this database holds nothing.
  $in docker run -d --name testdb -e POSTGRES_PASSWORD=test -p 127.0.0.1:5499:5432 --memory 400m \
    "$postgres" -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=200 >/dev/null
  for _ in $(seq 100); do
    $in docker exec testdb pg_isready -q -h 127.0.0.1 -U postgres && break
    sleep 0.3
  done
  local pids=() names=() failed=0 i
  programs myvm-lab-vm1 "${tests:-.}"/{store,auth,alert,hub}.test
  for name in store auth alert hub; do
    docker exec -e MYVM_TEST_DB=postgres://postgres:test@127.0.0.1:5499/postgres myvm-lab-vm1 \
      "/programs/$name.test" -test.parallel 3 -test.timeout 90s "$@" >"/tmp/myvm-lab-$name.log" 2>&1 & # more runs the database out of memory
    pids+=($!) names+=("$name")
    [ -z "${tests:-}" ] || wait $! || true # programs that look for races need a lot of memory, so one at a time
  done
  for i in "${!pids[@]}"; do
    wait "${pids[$i]}" && echo "ok   ${names[$i]}" || { echo "FAIL ${names[$i]} (status $?, 137 means out of memory)"; failed=1; }
    grep -vE '^(PASS|ok)$' "/tmp/myvm-lab-${names[$i]}.log" || true
    rm -f "/tmp/myvm-lab-${names[$i]}.log"
  done
  if $in docker logs testdb 2>&1 | grep -q 'terminated by signal 9'; then
    echo "the test database ran out of memory" >&2
  fi
  $in docker rm -fv testdb >/dev/null
  $in sh -c "rm -f /programs/*.test"
  space
  return $failed
}

# race: looks for data races in all tests, those with a database included. It needs a C
# compiler, so the tests are built inside the Go image. Everything it keeps is in ../.cache.
race() {
  check_space
  mkdir -p ../bin/race ../../.cache/go-linux ../../.cache/go-mod
  docker run --rm --name myvm-lab-race --memory 2500m --cpus 4 -v "$PWD/..:/src:ro" -v "$PWD/../bin/race:/out" \
    -v "$PWD/../../.cache/go-linux:/root/.cache/go-build" -v "$PWD/../../.cache/go-mod:/go/pkg/mod" -w /src "$golang" sh -ec '
      for name in store auth alert hub; do
        go test -c -race -p 3 -tags db,netgo,osusergo -ldflags "-s -w -linkmode=external -extldflags=-static" -o /out/$name.test ./internal/$name
      done
      go test -race -p 1 $(go list -f "{{if .TestGoFiles}}{{.ImportPath}}{{end}}" ./internal/... ./cmd/...)'
  tests=race run_db_tests "$@"
}

# These values protect nothing. The lab listens on this computer only and is thrown away.
key=lab-key-lab-key-lab-key-lab-key-lab
local_token=lab-token-lab-token-lab-token-lab-token
origin=${ORIGIN:-http://127.0.0.1:5174}
# SET=e2e gives the browser tests a database and agents of their own, new every time. The
# usual data stays, and "lab.sh stack" brings it back.
set=${SET:+-$SET}
database=myvm${SET:+_$SET}

# guarded <vm> <mode> [docker flags]: starts the agent and its Docker proxy the way a real
# installation does: only the proxy sees the Docker socket, and neither runs with privileges.
guarded() {
  local vm=$1 mode=$2
  shift 2
  local in="docker exec $vm"
  programs "$vm" agent
  local safe="--read-only --cap-drop ALL --security-opt no-new-privileges -v /programs:/lab:ro"
  $in docker rm -f myvm-agent myvm-docker-proxy >/dev/null 2>&1 || true
  $in docker network create myvm-internal >/dev/null 2>&1 || true
  [ -z "$set" ] || $in docker volume rm "myvm-agent$set" >/dev/null 2>&1 || true
  $in docker volume create "myvm-agent$set" >/dev/null
  $in docker run --rm -v "myvm-agent$set:/data" "$image" chown 65532:65532 /data
  $in docker run -d --name myvm-docker-proxy --label myvm.role=docker-proxy --network none $safe --memory 64m \
    -v myvm-socket:/run/myvm -v /var/run/docker.sock:/var/run/docker.sock:ro \
    -e MYVM_MODE="$mode" "$image" /lab/agent docker-proxy >/dev/null
  $in docker run -d --name myvm-agent --label myvm.role=agent --network myvm-internal $safe --memory 64m \
    --user 65532:65532 -v myvm-socket:/run/myvm -v "myvm-agent$set:/var/lib/myvm" \
    -e MYVM_MODE="$mode" "$@" "$image" /lab/agent run >/dev/null
}

# myvm <command>: runs a command of the server inside the first VM.
myvm() {
  local tty=-i
  [ -t 0 ] && tty=-it
  docker exec $tty myvm-lab-vm1 docker exec $tty myvm-backend /lab/myvm "$@"
}

# receiver: a pretend Telegram, webhook and heartbeat service. Its address looks public to
# the hub, which refuses to call anything else, but it only exists inside the lab.
receiver_ip=11.22.33.2
receiver() {
  local in="docker exec myvm-lab-vm1"
  $in docker rm -f lab-receiver >/dev/null 2>&1 || true
  $in docker network inspect lab-outside >/dev/null 2>&1 || $in docker network create --subnet 11.22.33.0/24 lab-outside >/dev/null
  $in docker run -d --name lab-receiver --network lab-outside --ip "$receiver_ip" --memory 32m -v /programs:/lab:ro -v myvm-lab-cert:/cert \
    "$image" /lab/receiver /cert/ca.pem api.telegram.org,hooks.example.com,hc.example.com >/dev/null
  for _ in $(seq 40); do
    seen >/dev/null 2>&1 && return
    sleep 0.1
  done
  echo "the receiver did not start" >&2
  return 1
}

# leftovers: removes what the browser tests and the load test made.
leftovers() {
  local in="docker exec myvm-lab-vm1" vm
  $in docker rm -f lab-receiver >/dev/null 2>&1 || true
  $in docker network rm lab-outside >/dev/null 2>&1 || true
  $in docker volume rm myvm-lab-cert >/dev/null 2>&1 || true
  for vm in myvm-lab-vm1 myvm-lab-vm2; do
    docker exec "$vm" sh -c 'docker rm -f $(docker ps -aq --filter name=^e2e-)' >/dev/null 2>&1 || true
    docker exec "$vm" sh -c 'docker rm -f $(docker ps -aq --filter volume=myvm-agent-e2e --filter volume=myvm-agent-load)' >/dev/null 2>&1 || true
    docker exec "$vm" docker volume rm -f myvm-agent-e2e myvm-agent-load >/dev/null 2>&1 || true
  done
  $in docker exec myvm-db psql -qU myvm -c 'DROP DATABASE IF EXISTS myvm_e2e WITH (FORCE)' -c 'DROP DATABASE IF EXISTS myvm_load WITH (FORCE)' 2>/dev/null || true
}

# load: ten busy VMs with 30 days of history. Writes about 0.5 GB and removes it afterwards.
load() {
  local in="docker exec myvm-lab-vm1"
  SET=load ./lab.sh stack
  $in docker rm -f lab-load >/dev/null 2>&1 || true
  $in docker run -d --name lab-load --network myvm-internal --memory 200m -v /programs:/lab:ro \
    -e LOAD_DB=postgres://myvm_app:lab-app@myvm-db:5432/myvm_load -e LOAD_WEB=http://myvm-backend:8080 -e LOAD_AGENTS=ws://myvm-backend:8081 -e LOAD_ORIGIN="$origin" \
    "$image" /lab/load 30s >/dev/null
  while [ "$($in docker inspect -f '{{.State.Running}}' lab-load)" = true ]; do
    if $in docker logs lab-load 2>&1 | grep -q 'one open page'; then
      $in docker stats --no-stream --format '{{.Name}} {{.MemUsage}} {{.CPUPerc}}' myvm-backend myvm-db
      break
    fi
    if [ "$(lab_mb)" -gt "$max_lab_mb" ]; then
      echo "stopped: the lab grew above $max_lab_mb MB" >&2
      break
    fi
    sleep 3
  done
  $in docker logs lab-load
  echo "from the log of the hub, then of the database:"
  $in docker logs myvm-backend 2>&1 | grep -E 'WARN|ERROR' | tail -15 || true
  $in docker logs --since 5m myvm-db 2>&1 | grep -E 'ERROR|FATAL|PANIC|signal|WARNING' | tail -15 || true
  $in docker rm -f lab-load >/dev/null
  space
  SET= ./lab.sh stack
}

# seen: what the hub sent to the receiver.
seen() { docker exec myvm-lab-vm1 docker exec lab-receiver wget -qO- http://127.0.0.1/; }

# stack: runs MyVM itself on the first VM, with the agent that belongs to it.
stack() {
  check_space
  local in="docker exec myvm-lab-vm1"
  programs myvm-lab-vm1 myvm receiver load
  local hub="-v /programs:/lab:ro -e MYVM_DB_PASSWORD=lab-app -e MYVM_KEY=$key -e MYVM_PUBLIC_URL=$origin
    -e MYVM_DB_URL=postgres://myvm_app@myvm-db:5432/$database -e MYVM_LOCAL_AGENT_TOKEN=$local_token
    -e MYVM_AGENT_URL=ws://127.0.0.1:8081 -e MYVM_METRICS_TOKEN=lab-metrics-lab-metrics-lab-metrics"
  $in docker network create myvm-internal >/dev/null 2>&1 || true
  $in docker rm -f myvm-backend >/dev/null 2>&1 || true
  $in docker container inspect myvm-db >/dev/null 2>&1 ||
    $in docker run -d --name myvm-db --label myvm.role=database --network myvm-internal --memory 256m \
      -e POSTGRES_USER=myvm -e POSTGRES_PASSWORD=lab-admin -v myvm-db:/var/lib/postgresql "$postgres" >/dev/null
  if [ -n "$set" ]; then
    for _ in $(seq 60); do
      $in docker exec myvm-db pg_isready -q -h 127.0.0.1 -U myvm && break
      sleep 0.25
    done
    $in docker exec myvm-db psql -qU myvm -c "DROP DATABASE IF EXISTS $database WITH (FORCE)" -c "CREATE DATABASE $database" 2>/dev/null
    receiver
    hub="$hub --add-host api.telegram.org:$receiver_ip --add-host hooks.example.com:$receiver_ip --add-host hc.example.com:$receiver_ip
      -v myvm-lab-cert:/cert:ro -e SSL_CERT_FILE=/cert/ca.pem"
  else
    leftovers
  fi
  $in docker run --rm --network myvm-internal $hub -e MYVM_DB_ADMIN_PASSWORD=lab-admin \
    -e MYVM_DB_ADMIN_URL="postgres://myvm@myvm-db:5432/$database" "$image" /lab/myvm migrate
  $in docker run -d --name myvm-backend --label myvm.role=backend --network myvm-internal --memory 128m \
    --user 65532:65532 --read-only --cap-drop ALL --security-opt no-new-privileges \
    -p 8080:8080 -p 8081:8081 $hub "$image" /lab/myvm serve >/dev/null
  for _ in $(seq 40); do
    $in docker exec myvm-backend /lab/myvm health >/dev/null 2>&1 && break
    sleep 0.25
  done
  $in docker exec myvm-backend /lab/myvm health
  [ -z "$set" ] || $in docker network connect lab-outside myvm-backend
  guarded myvm-lab-vm1 "${MODE:-control}" -e MYVM_HUB=ws://myvm-backend:8081 -e MYVM_TOKEN=$local_token -e MYVM_NAME=vm-1
  # The second VM joined earlier and still has its credential, so it needs no new token.
  if [ -z "$set" ] && docker exec myvm-lab-vm2 docker volume inspect myvm-agent >/dev/null 2>&1; then
    join "" monitor "Online shop"
  fi
  space
}

# join <token> [mode] [note]: connects the second VM with a token from the page.
join() {
  # Containers inside the pretend VM do not know the names of the network outside it.
  local ip
  ip=$(docker exec myvm-lab-vm2 getent hosts vm1 | cut -d' ' -f1)
  guarded myvm-lab-vm2 "${2:-monitor}" --add-host "vm1:$ip" -e MYVM_HUB=ws://vm1:8081 -e MYVM_TOKEN="$1" -e MYVM_NOTE="${3:-}"
}

# samples: containers in every state MyVM knows, spread over both VMs.
samples() {
  check_space
  local run="docker run -d --log-opt max-size=2m --log-opt max-file=1"
  docker exec -i myvm-lab-vm1 sh -e <<SH
docker rm -f site notes >/dev/null 2>&1 || true
docker network create shop >/dev/null 2>&1 || true
$run --name site --network shop --memory 64m $image sh -c 'while :; do echo "GET /products 200 in 12 ms"; sleep 2; done' >/dev/null
$run --name notes --network shop --label myvm.protect=true $image sleep 100000 >/dev/null
SH
  docker exec -i myvm-lab-vm2 sh -e <<SH
docker rm -f shop-api invoice backup web queue spare retry old-job >/dev/null 2>&1 || true
$run --name web --cpus 0.3 $image sh -c 'while :; do echo "GET / 200"; for i in \$(seq 20000); do :; done; sleep 0.2; done' >/dev/null
$run --name shop-api --memory 40m --memory-swap 40m $image sh -c 'x=; while :; do x=\$x\$(head -c 1500000 /dev/zero | tr "\\\\0" x); echo "INFO cache holds \${#x} bytes"; sleep 2; done' >/dev/null
$run --name invoice $image sh -c 'echo "connecting with password=hunter2-very-secret"; echo "ERROR: database refused the connection" >&2; sleep 3; exit 3' >/dev/null
$run --name backup $image sh -c 'echo "backup of 3 databases written"; sleep 2' >/dev/null
$run --name old-job $image sh -c 'echo "FATAL: disk is read-only" >&2; sleep 2; exit 1' >/dev/null
$run --name queue $image sleep 100000 >/dev/null
docker pause queue >/dev/null
docker create --name spare $image sleep 1 >/dev/null
$run --name retry --restart always $image sh -c 'echo "cannot find config.yml"; sleep 1; exit 2' >/dev/null
docker wait old-job >/dev/null
sleep 2
docker rm old-job >/dev/null
SH
}

case "${1:-}" in
  up) up ;;
  test) shift; run_tests "$@" ;;
  db) shift; run_db_tests "$@" ;;
  stack) stack ;;
  join) shift; join "$@" ;;
  samples) samples ;;
  race) shift; race "$@" ;;
  seen) seen ;;
  load) load ;;
  myvm) shift; myvm "$@" ;;
  space) space ;;
  down) docker compose down --volumes --timeout 5 ;;
  *) echo "usage: lab.sh up | test [flags] | db [flags] | race | stack | myvm <command> | join <token> | samples | seen | load | space | down" >&2; exit 2 ;;
esac
