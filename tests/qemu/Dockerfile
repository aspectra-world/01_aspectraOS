# QEMU test runner (native arch; x86_64 guest via TCG when the host is arm64).
FROM debian:trixie
RUN apt-get update && apt-get install -y --no-install-recommends \
      qemu-system-x86 qemu-utils ovmf xorriso python3 ca-certificates procps \
 && rm -rf /var/lib/apt/lists/*
