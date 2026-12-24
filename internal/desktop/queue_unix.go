//go:build linux || darwin

package desktop

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func lockQueue(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }

func platformID(_ *os.File, info os.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}
