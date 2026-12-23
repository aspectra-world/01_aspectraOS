#!/bin/sh
# runs inside the VM: one step of TestRealArray, then off
exec > /dev/console 2>&1
export LC_ALL=C AOS_RAID_STEP=$(sed 's/.*aos=//' /proc/cmdline)
/raid.test -test.v -test.run TestRealArray
echo "exit $?"; cat /proc/mdstat; sync
poweroff -f
