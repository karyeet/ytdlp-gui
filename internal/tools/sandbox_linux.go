package tools

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

const (
	readFile = unix.LANDLOCK_ACCESS_FS_READ_FILE
	readDir  = readFile | unix.LANDLOCK_ACCESS_FS_READ_DIR
	runFile  = readFile | unix.LANDLOCK_ACCESS_FS_EXECUTE
	scratch  = readDir | unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REFER
)

func allowPath(rules int, path string, rights uint64) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	attr := unix.LandlockPathBeneathAttr{Allowed_access: rights, Parent_fd: int32(fd)}
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(rules), unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func restrictFiles(cmd *exec.Cmd) error {
	return createAndRestrict(unix.LANDLOCK_ACCESS_FS_TRUNCATE*2-1, cmd)
}

func createAndRestrict(handled uint64, cmd *exec.Cmd) error {
	// Require ABI 3 (truncate mediation). Pass only the first u64 of the
	// extensible ruleset so older supported kernels accept the structure.
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&handled)), 8, 0)
	if errno != 0 {
		return fmt.Errorf("Landlock ABI 3 or newer required: %w", errno)
	}
	defer unix.Close(int(fd))
	if err := allowPath(int(fd), cmd.Dir, scratch); err != nil {
		return err
	}
	if err := allowPath(int(fd), cmd.Path, runFile); err != nil {
		return err
	}
	bin := toolBin(cmd)
	if !validate.LocalPath(bin) {
		return unix.EINVAL
	}
	rules := []struct {
		rights uint64
		paths  []string
	}{
		{readDir, []string{"/lib", "/lib64", "/usr/lib", "/usr/lib64", "/etc/ssl/certs", "/usr/share/ca-certificates", "/usr/share/zoneinfo"}},
		{readFile, []string{"/etc/ld.so.cache", "/etc/resolv.conf", "/etc/hosts", "/etc/host.conf", "/etc/nsswitch.conf", "/etc/gai.conf", "/etc/localtime", "/dev/urandom", "/dev/random", "/proc/cpuinfo", "/proc/meminfo"}},
		{runFile, []string{"/lib64/ld-linux-x86-64.so.2", "/lib/ld-linux-aarch64.so.1", filepath.Join(bin, "deno"), filepath.Join(bin, "ffmpeg"), filepath.Join(bin, "ffprobe")}},
		{readFile | unix.LANDLOCK_ACCESS_FS_WRITE_FILE, []string{"/dev/null"}},
	}
	for _, rule := range rules {
		if err := addRules(int(fd), rule.paths, rule.rights); err != nil {
			return err
		}
	}
	return enableRestrictions(int(fd), noNewPrivileges)
}

func addRules(fd int, paths []string, rights uint64) error {
	for _, path := range paths {
		if err := allowPath(fd, path, rights); err != nil && err != unix.ENOENT {
			return err
		}
	}
	return nil
}

func noNewPrivileges() error { return unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0) }
func enableRestrictions(fd int, lock func() error) error {
	if err := lock(); err != nil {
		return err
	}
	_, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(fd), 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func Start(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	configureProcess(cmd)
	result := make(chan error, 1)
	go func() {
		// The child inherits Landlock at fork. Never release this thread back
		// to Go's scheduler after changing its security context.
		runtime.LockOSThread()
		err := restrictFiles(cmd)
		if err == nil {
			err = cmd.Start()
		}
		result <- err
	}()
	return cmd.Wait, <-result
}
