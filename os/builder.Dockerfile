# ISO assembly tools (amd64: grub-pc-bin exists only for x86).
FROM --platform=linux/amd64 debian:trixie
RUN apt-get update && apt-get install -y --no-install-recommends \
      squashfs-tools xorriso grub-pc-bin grub-efi-amd64-bin grub-common mtools dosfstools ca-certificates \
 && rm -rf /var/lib/apt/lists/*
