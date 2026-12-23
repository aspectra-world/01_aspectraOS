package system

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

// udev puts an array together only when all its disks are there, and Debian's
// timer for the rest does not run when the initramfs saw the first disk. So the
// server would come up without the data exactly when the array should help.
// Runs before Docker: apps must never write into the empty folder. Written by
// aspectrad because updates bring only the program, not new system files.
const raidStart = `#!/bin/sh
# Written by aspectraOS: starts arrays that miss a disk.
inactive() {
  for a in /sys/block/md*/md/array_state; do
    [ -e "$a" ] && [ "$(cat "$a")" = inactive ] && echo "$a" | cut -d/ -f4
  done
}
udevadm settle --timeout=30
n=0
while [ -n "$(inactive)" ] && [ $n -lt 20 ]; do sleep 1; n=$((n + 1)); done # slow disks
for md in $(inactive); do mdadm --run "/dev/$md"; done
exit 0
`

const raidUnit = `[Unit]
Description=Start disk arrays that miss a disk
DefaultDependencies=no
After=systemd-udev-trigger.service systemd-remount-fs.service
Before=local-fs.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/sbin/aspectra-raid-start

[Install]
WantedBy=local-fs.target
`

func (f *Formatter) raidAtBoot(ctx context.Context) error {
	for p, s := range map[string]struct {
		text string
		mode os.FileMode
	}{"/usr/local/sbin/aspectra-raid-start": {raidStart, 0o755}, "/etc/systemd/system/aspectra-raid.service": {raidUnit, 0o644}} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(s.text), s.mode); err != nil {
			return err
		}
	}
	return f.run(ctx, time.Minute, "systemctl", "enable", "aspectra-raid.service")
}
