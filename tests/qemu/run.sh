#!/bin/bash
# Automated ISO test in QEMU. Usage: tests/qemu/run.sh [path/to/aspectraOS.iso]
# Results: tests/qemu/out/ (serial logs, report.txt). Needs only Docker.
set -euo pipefail
cd "$(dirname "$0")/../.."
ISO=${1:-release/aspectraOS.iso}
[ -f "$ISO" ] || { echo "ISO nicht gefunden: $ISO" >&2; exit 1; }
mkdir -p tests/qemu/out
# self-update releases (version of the ISO + 1/2/3), served by a fake GitHub API
ISOVER=${ASPECTRA_ISO_VERSION:-}
if [ -n "$ISOVER" ] && [ -f .secrets/update.key ]; then tests/qemu/make-fixtures.sh "$ISOVER"; else echo "self-update fixtures skipped (no version/key)"; fi
docker build -q -t aspectra-qemu-test tests/qemu >/dev/null
docker run --rm --name aspectra-qemu-test \
  -v "$PWD/$ISO:/iso/aspectraOS.iso:ro" -v "$PWD/tests:/tests:ro" -v "$PWD/tests/qemu/out:/out" \
  -p 127.0.0.1:18080:18080 \
  aspectra-qemu-test python3 /tests/qemu/qemu_test.py
