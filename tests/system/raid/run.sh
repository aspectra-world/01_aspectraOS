#!/bin/bash
# Real disks in a real (emulated) Debian: create a mirror, start without one of
# the disks, put a new one in, swap a working one, dissolve, build a RAID 5.
#   cd backend && GOOS=linux CGO_ENABLED=0 go test -c -o bin/raid.test ./internal/system
#   docker build --target root -t aspectra-test-raid-root tests/system/raid
#   docker build --target run -t aspectra-test-raid tests/system/raid
#   docker create --name aos-st-root aspectra-test-raid-root; docker export aos-st-root | \
#     docker run -i --rm -v "$PWD/backend/bin/raid.test:/raid.test:ro" aspectra-test-raid; docker rm aos-st-root
set -e
Q="qemu-system-x86_64 -cpu max" TTY=ttyS0
[ "$(uname -m)" = aarch64 ] && Q="qemu-system-aarch64 -M virt -cpu cortex-a72" TTY=ttyAMA0
mkdir -p /w && cd /w
mkdir /tree && tar -x -C /tree
cp /raid.test /tree/raid.test
truncate -s 3G root.img && mkfs.ext4 -q -d /tree root.img
for i in 1 2 3 4; do truncate -s 1200M d$i.img; done
boot() { # step, disks …
  local step=$1 d=(); shift
  for x in "$@"; do d+=(-drive "file=$x.img,format=raw,if=virtio,cache=unsafe"); done
  timeout 420 $Q -accel tcg,thread=multi -smp 3 -m 1024 -nographic -no-reboot -net none \
    -kernel /tree/vmlinuz -initrd /tree/initrd.img -append "root=/dev/vda rw console=$TTY quiet aos=$step" \
    -drive file=root.img,format=raw,if=virtio,cache=unsafe "${d[@]}" > "$step.log" 2>&1 || true
  if grep -q -- "--- PASS: TestRealArray" "$step.log"; then echo "PASS $step (${SECONDS}s)"; else echo "FAIL $step (${SECONDS}s)"; tail -70 "$step.log"; exit 1; fi
}
[ -e /tree/vmlinuz ] || { ln -s boot/vmlinuz-* /tree/vmlinuz; ln -s boot/initrd.img-* /tree/initrd.img; }
boot create d1 d2 d3
boot degraded d2 d3      # d1 died
boot swap d2 d3 d4
echo "all passed"
