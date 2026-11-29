#!/bin/bash
# Reproducible ISO build – everything runs in Docker. Usage: os/build-iso.sh [VERSION]
# Requires backend/bin/aspectrad-amd64 (built by `make backend`, which `make iso` does).
set -euo pipefail
VERSION=${1:-0.1.0}
cd "$(dirname "$0")/.."
[ -x backend/bin/aspectrad-amd64 ] || { echo "backend/bin/aspectrad-amd64 fehlt – bitte 'make iso' verwenden" >&2; exit 1; }
mkdir -p release
docker volume create aspectra-iso-cache >/dev/null
echo "» Rootfs bauen (linux/amd64)"
docker build --platform linux/amd64 --build-arg VERSION="$VERSION" -f os/rootfs.Dockerfile -t "aspectra-rootfs:$VERSION" .
echo "» Builder-Image"
docker build --platform linux/amd64 -q -t aspectra-iso-builder -f os/builder.Dockerfile os >/dev/null
cid=$(docker create --platform linux/amd64 "aspectra-rootfs:$VERSION" /bin/true)
trap 'docker rm -f "$cid" >/dev/null 2>&1' EXIT
docker export "$cid" | docker run --rm -i --platform linux/amd64 -e VERSION="$VERSION" \
  -v "$PWD/os/make-iso.sh:/make-iso.sh:ro" -v "$PWD/release:/out" -v aspectra-iso-cache:/work \
  aspectra-iso-builder bash /make-iso.sh
docker run --rm -v aspectra-iso-cache:/work alpine:3 rm -rf /work/rootfs /work/iso
echo "ISO: release/aspectraOS.iso"
