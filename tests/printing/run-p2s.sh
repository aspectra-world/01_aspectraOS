#!/bin/bash
# P2S integration test: printersim in P2S mode (strict project_file check, AMS HT,
# dead port-6000 camera) + mediamtx as RTSPS camera on 322 in the same network
# namespace; the real client code (incl. ffmpeg) runs against both.
set -euo pipefail
cd "$(dirname "$0")/../.."
NET=aspectra-printsim
CERTS=$(mktemp -d)
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=printersim" -keyout "$CERTS/key.pem" -out "$CERTS/cert.pem" 2>/dev/null
chmod 644 "$CERTS"/*.pem
docker network create $NET >/dev/null 2>&1 || true
docker rm -f printersim printercam >/dev/null 2>&1 || true
docker run -d --name printersim --network $NET -e SIM_MODEL=P2S -e SIM_SERIAL=22E0AB000000001 -e SIM_PRINT_SECONDS=8 -e SIM_CLOUD_UID=4711 -e SIM_CLOUD_TOKEN=sim-token \
  -v "$PWD/backend:/src" -v aspectra-gocache:/go -w /src golang:1-trixie go run ./tools/printersim >/dev/null
trap 'docker rm -f printersim printercam >/dev/null 2>&1; docker network rm $NET >/dev/null 2>&1 || true; rm -rf "$CERTS"' EXIT
for i in $(seq 1 60); do docker logs printersim 2>&1 | grep -q "ready" && break; sleep 2; done
docker run -d --name printercam --network container:printersim -v "$PWD/tests/printing/mediamtx.yml:/mediamtx.yml:ro" -v "$CERTS:/certs:ro" \
  bluenviron/mediamtx:latest-ffmpeg >/dev/null
sleep 5
docker run --rm --network $NET -e PRINTER_SIM_P2S=printersim -v "$PWD/backend:/src" -v aspectra-gocache:/go -w /src \
  aspectra-dev-backend sh -c 'go test -count=1 -timeout 240s -run "TestP2SAgainstSimulator|TestCloudHybridAgainstSimulator" -v ./internal/printing/'
