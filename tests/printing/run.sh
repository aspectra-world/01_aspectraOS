#!/bin/bash
# Runs the printing integration test: tools/printersim (simulated Bambu A1:
# MQTT/TLS, FTPS with session reuse, camera) and the real client code against it.
set -euo pipefail
cd "$(dirname "$0")/../.."
NET=aspectra-printsim
docker network create $NET >/dev/null 2>&1 || true
docker rm -f printersim >/dev/null 2>&1 || true
docker run -d --name printersim --network $NET -e SIM_PRINT_SECONDS=8 -v "$PWD/backend:/src" -v aspectra-gocache:/go -w /src \
  golang:1-trixie go run ./tools/printersim >/dev/null
trap 'docker rm -f printersim >/dev/null 2>&1; docker network rm $NET >/dev/null 2>&1 || true' EXIT
for i in $(seq 1 60); do docker logs printersim 2>&1 | grep -q "ready" && break; sleep 2; done
docker run --rm --network $NET -e PRINTER_SIM=printersim -v "$PWD/backend:/src" -v aspectra-gocache:/go -w /src \
  golang:1-trixie go test -count=1 -timeout 150s -run TestAgainstSimulator -v ./internal/printing/
