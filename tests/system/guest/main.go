// A tiny guest system for the VM tests. It counts seconds in memory and writes
// the count to the disk, so a test can see from outside whether the machine
// runs, and whether a snapshot brought back memory and disk. The power button
// switches it off, as in a real system.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	syscall.Mount("dev", "/dev", "devtmpfs", 0, "")
	mods, _ := filepath.Glob("/mods/*.ko")
	sort.Strings(mods)
	empty := []byte{0}
	for _, m := range mods {
		if f, err := os.Open(m); err == nil {
			_, _, e := syscall.Syscall(313, f.Fd(), uintptr(unsafe.Pointer(&empty[0])), 0) // finit_module
			if e != 0 && e != syscall.EEXIST {
				fmt.Println(m, e)
			}
			f.Close()
		}
	}
	var disk *os.File
	for i := 0; i < 100 && disk == nil; i++ {
		disk, _ = os.OpenFile("/dev/vda", os.O_RDWR|syscall.O_SYNC, 0)
		time.Sleep(100 * time.Millisecond)
	}
	off := make(chan bool, 8)
	evs, _ := filepath.Glob("/dev/input/event*")
	for _, p := range evs {
		go func() {
			f, err := os.Open(p)
			if err != nil {
				return
			}
			b := make([]byte, 24)
			for {
				if n, err := f.Read(b); err != nil || n < 24 {
					return
				}
				if binary.LittleEndian.Uint16(b[16:]) == 1 && binary.LittleEndian.Uint16(b[18:]) == 116 { // KEY_POWER
					off <- true
				}
			}
		}()
	}
	fmt.Println("guest ready", len(evs), "inputs")
	for n := 1; ; n++ {
		if disk != nil {
			s := make([]byte, 512)
			copy(s, fmt.Sprintf("COUNT %08d\n", n))
			disk.WriteAt(s, 0)
		}
		select {
		case <-off:
			if disk != nil {
				s := make([]byte, 512)
				copy(s, "CLEAN SHUTDOWN\n")
				disk.WriteAt(s, 512)
			}
			syscall.Sync()
			syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
		case <-time.After(time.Second):
		}
	}
}
