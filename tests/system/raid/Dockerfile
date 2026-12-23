# A real Debian (kernel, systemd, udev, mdadm) as a disk image for run.sh:
# Docker's own kernel has no RAID.
FROM debian:trixie-slim AS root
RUN apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
    systemd systemd-sysv dbus udev kmod linux-image-$(dpkg --print-architecture) initramfs-tools mdadm parted e2fsprogs util-linux && rm -rf /var/lib/apt/lists/*
COPY step.sh /step.sh
COPY raidtest.service /etc/systemd/system/
RUN cd /etc/systemd/system && mkdir -p multi-user.target.wants && ln -s ../raidtest.service multi-user.target.wants/ \
 && ln -s /dev/null mdmonitor.service && echo '/dev/vda / ext4 defaults 0 1' > /etc/fstab

FROM debian:trixie-slim AS run
RUN apt-get update -q && apt-get install -y -q --no-install-recommends e2fsprogs qemu-system-arm qemu-system-x86 && rm -rf /var/lib/apt/lists/*
COPY run.sh /run.sh
ENTRYPOINT ["/bin/bash", "/run.sh"]
