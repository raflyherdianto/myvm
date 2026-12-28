#!/usr/bin/env bash
# Installs MyVM on the first pretend VM the way the README says, from images built here.
# Run "lab.sh down" and "lab.sh up" first for an empty VM.
set -euo pipefail
cd "$(dirname "$0")"
images=myvm-test
for i in backend agent; do
  docker buildx build -q --load --target $i --build-arg VERSION=test --build-arg IMAGES=$images -t $images/myvm-$i:latest .. >/dev/null &
done
docker buildx build -q --load --build-context backend=.. -t $images/myvm-frontend:latest ../../frontend >/dev/null &
wait
docker save $images/myvm-{backend,agent,frontend}:latest | docker exec -i myvm-lab-vm1 docker load -q
docker save $images/myvm-agent:latest | docker exec -i myvm-lab-vm2 docker load -q
docker exec -i myvm-lab-vm1 sh -ec '
  mkdir -p /root/myvm && cd /root/myvm
  docker run --rm -u "$(id -u):$(id -g)" -v "$PWD:/out" '$images'/myvm-backend:latest init http://127.0.0.1:18080
  # The page has no tunnel here, so it is published to the computer that runs the lab.
  printf "services:\n  frontend:\n    ports: [\"8080:8080\"]\n" > compose.override.yml
  ls -la
  docker compose up -d --quiet-pull 2>&1 | tail -20
  docker compose ps -a --format "{{.Name}} {{.Status}}"'
