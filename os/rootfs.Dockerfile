# aspectraOS root filesystem (Debian 13 "trixie", amd64).
# The same tree is used as live/installer system and as installed system.
# Build context: repository root. Built by os/build-iso.sh.
FROM --platform=linux/amd64 debian:trixie

ARG VERSION=0.1.0
ENV DEBIAN_FRONTEND=noninteractive LC_ALL=C.UTF-8

# Base system, kernel, bootloaders, live-boot (inactive on installed systems), installer tools
RUN sed -i 's/^Components: main$/Components: main contrib non-free-firmware/' /etc/apt/sources.list.d/debian.sources \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      systemd systemd-sysv systemd-resolved systemd-timesyncd dbus udev kmod \
      linux-image-amd64 initramfs-tools live-boot live-boot-initramfs-tools \
      grub-pc-bin grub-efi-amd64-bin grub2-common efibootmgr \
      firmware-linux-free firmware-realtek firmware-bnx2 \
      e2fsprogs dosfstools gdisk parted squashfs-tools util-linux fdisk \
      whiptail ca-certificates curl gnupg apt-transport-https ffmpeg restic rclone \
      smartmontools mdadm samba smbclient cifs-utils nfs-common nfs-kernel-server wsdd2 nut-server nut-client \
      iproute2 iputils-ping netbase nftables iptables \
      avahi-daemon libnss-mdns \
      qemu-guest-agent \
      sudo less nano procps psmisc lsof eject coreutils \
 && apt-get clean && rm -rf /var/lib/apt/lists/*
# file sharing and UPS services stay off until they are set up in aspectraOS
RUN for u in smbd nmbd samba-ad-dc nfs-server nfs-kernel-server wsdd2 nut-server nut-monitor nut-driver.target nut-driver-enumerator.path smartmontools smartd; do \
      systemctl disable "$u" >/dev/null 2>&1 || true; done; \
    systemctl mask mdmonitor.service # aspectrad watches the arrays itself

# Docker Engine + Compose from Docker's official apt repository (updates via apt)
RUN install -m 0755 -d /etc/apt/keyrings \
 && curl -fsSL https://download.docker.com/linux/debian/gpg -o /etc/apt/keyrings/docker.asc \
 && echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian trixie stable" > /etc/apt/sources.list.d/docker.list \
 && apt-get update \
 && apt-get install -y --no-install-recommends docker-ce docker-ce-cli containerd.io docker-compose-plugin docker-buildx-plugin \
 && apt-mark hold docker-ce docker-ce-cli containerd.io docker-compose-plugin docker-buildx-plugin \
 && apt-get clean && rm -rf /var/lib/apt/lists/*

COPY os/overlay/ /
COPY backend/bin/aspectrad-amd64 /opt/aspectra/bin/aspectrad
COPY catalog/ /opt/aspectra/catalog/
COPY README.md /opt/aspectra/README

RUN set -e \
 && echo "ASPECTRA_VERSION=${VERSION}" > /etc/aspectra-release \
 && echo "aspectra" > /etc/hostname \
 && sed -i "s/^PRETTY_NAME=.*/PRETTY_NAME=\"aspectraOS ${VERSION} (Debian 13)\"/" /usr/lib/os-release \
 && chmod 0755 /opt/aspectra/bin/aspectrad /usr/sbin/aspectra-install \
 && useradd -m -s /bin/bash -G sudo,docker aspectra && passwd -l aspectra && passwd -l root \
 && systemctl enable systemd-networkd systemd-resolved systemd-timesyncd avahi-daemon docker containerd aspectrad aspectra-installer \
 && (systemctl disable apt-daily.timer apt-daily-upgrade.timer || true) \
 && mkdir -p /var/lib/aspectra && chmod 0700 /var/lib/aspectra \
 && update-initramfs -u -k all \
 && rm -rf /var/log/*.log /var/cache/apt/*.bin /tmp/* /var/tmp/* \
 && truncate -s0 /etc/machine-id
