package vm

import (
	"os"
	"syscall"
)

// diskUsage: bytes really used by a sparse disk image.
func diskUsage(fi os.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * 512
	}
	return fi.Size()
}
