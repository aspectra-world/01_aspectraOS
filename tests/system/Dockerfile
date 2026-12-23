# A small aspectraOS without the ISO: Debian with systemd, QEMU, restic and the
# NAS clients. aspectrad and its unit are copied in by run.py.

# the guest system for the VM tests: Debian's kernel and one program, as an ISO
FROM golang:1-trixie AS init
COPY guest/main.go /src/main.go
RUN cd /src && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags '-s -w' -o /init main.go

FROM debian:trixie-slim AS guest
RUN dpkg --add-architecture amd64 && apt-get update -q \
 && apt-get install -y -q --no-install-recommends grub-common xorriso mtools cpio kmod xz-utils \
 && mkdir /x && cd /tmp && K=$(apt-cache depends linux-image-cloud-amd64:amd64 | sed -n 's/.*Depends: \(linux-image-[0-9][^ :]*\).*/\1/p' | head -1) \
 && apt-get download "$K:amd64" grub-pc-bin:amd64 && for d in *.deb; do dpkg -x "$d" /x; done
COPY --from=init /init /g/init
RUN set -e; mkdir -p /g/dev /g/mods /iso/boot/grub; R=/x; [ -d /x/lib/modules ] || R=/x/usr; V=$(ls $R/lib/modules); depmod -b $R $V; i=10; \
    for m in $(modprobe -d $R -S $V -a --show-depends virtio_pci virtio_blk button evdev | awk '$1=="insmod"{print $2}' | awk '!s[$0]++'); do \
      case $m in *.xz) xz -dc $m ;; *.zst) zstd -dc $m ;; *) cat $m ;; esac > /g/mods/$i-$(basename $m | sed 's/\.ko.*//').ko; i=$((i+1)); done; ls /g/mods; \
    (cd /g && find . | cpio -o -H newc --quiet | gzip) > /iso/boot/initrd; cp /x/boot/vmlinuz-* /iso/boot/vmlinuz; \
    printf 'set timeout=0\nmenuentry t {\n linux /boot/vmlinuz console=tty0 panic=5\n initrd /boot/initrd\n}\n' > /iso/boot/grub/grub.cfg; \
    grub-mkrescue -d /x/usr/lib/grub/i386-pc -o /guest.iso /iso

FROM debian:trixie-slim
RUN apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
    systemd systemd-sysv dbus ca-certificates iproute2 procps python3 curl \
    restic rclone cifs-utils nfs-common smbclient \
    qemu-system-x86 qemu-utils ovmf swtpm xz-utils \
 && rm -rf /var/lib/apt/lists/* \
 && systemctl mask systemd-networkd-wait-online.service getty.target console-getty.service systemd-logind.service
COPY --from=guest /guest.iso /guest.iso
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
