#!/bin/bash
# Runs inside the builder container. stdin: tar stream of the exported rootfs.
set -euo pipefail
W=/work
rm -rf "$W/rootfs" "$W/iso"
mkdir -p "$W/rootfs" "$W/iso/live" "$W/iso/boot/grub"
echo "» Rootfs entpacken"
tar -x --numeric-owner -C "$W/rootfs"
cd "$W/rootfs"
rm -f .dockerenv
rm -f etc/resolv.conf && ln -s /run/systemd/resolve/resolv.conf etc/resolv.conf
printf '127.0.0.1\tlocalhost\n127.0.1.1\taspectra aspectra.local\n::1\tlocalhost ip6-localhost ip6-loopback\n' > etc/hosts
echo aspectra > etc/hostname
KVER=$(ls boot/vmlinuz-* | sed 's#boot/vmlinuz-##' | sort -V | tail -1)
cp "boot/vmlinuz-$KVER" "$W/iso/live/vmlinuz"
cp "boot/initrd.img-$KVER" "$W/iso/live/initrd.img"
echo "» SquashFS erzeugen (Kernel $KVER)"
for d in proc sys dev run tmp; do mkdir -p "$W/rootfs/$d"; find "$W/rootfs/$d" -mindepth 1 -delete 2>/dev/null || true; done
chmod 1777 "$W/rootfs/tmp"
mkdir -p "$W/rootfs/etc/network"
mksquashfs "$W/rootfs" "$W/iso/live/filesystem.squashfs" -comp zstd -Xcompression-level 15 -noappend -no-progress -quiet
mkdir -p "$W/iso/.disk" && echo "aspectraOS ${VERSION} $(date -u +%F)" > "$W/iso/.disk/info"
cat > "$W/iso/boot/grub/grub.cfg" <<GRUB
set timeout=8
set default=0
insmod all_video
insmod gfxterm
serial --speed=115200
terminal_input console serial
terminal_output console serial
set menu_color_normal=light-gray/black
set menu_color_highlight=black/light-cyan

menuentry "aspectraOS ${VERSION} installieren" {
  linux /live/vmlinuz boot=live components quiet splash=off aspectra.mode=install console=ttyS0,115200n8 console=tty1
  initrd /live/initrd.img
}
menuentry "aspectraOS installieren (kompatible Grafik)" {
  linux /live/vmlinuz boot=live components nomodeset aspectra.mode=install console=ttyS0,115200n8 console=tty1
  initrd /live/initrd.img
}
GRUB
echo "» ISO erzeugen"
grub-mkrescue -o /out/aspectraOS.iso "$W/iso" -- -volid ASPECTRAOS 2>&1 | grep -v "^xorriso : UPDATE" || true
[ -s /out/aspectraOS.iso ] || { echo "ISO wurde nicht erzeugt" >&2; exit 1; }
cd /out && sha256sum aspectraOS.iso > aspectraOS.iso.sha256
echo "» Fertig: $(du -h /out/aspectraOS.iso | cut -f1)"
cat /out/aspectraOS.iso.sha256
