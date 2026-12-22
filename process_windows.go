package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

const executableSuffix = ".exe"

func taskkillPath(systemDir func() (string, error)) (string, error) {
	dir, err := systemDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "taskkill.exe"), nil
}

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Cancel = func() error { return cancelProcess(cmd.Process, windows.GetSystemDirectory) }
}

// Stop the process tree when possible. If taskkill is unavailable, still
// stop the downloader instead of leaving it running after cancellation.
func cancelProcess(process *os.Process, systemDir func() (string, error)) error {
	tool, err := taskkillPath(systemDir)
	if err == nil {
		kill := exec.Command(tool, "/T", "/F", "/PID", strconv.Itoa(process.Pid))
		kill.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		if kill.Run() == nil {
			return nil
		}
	}
	return process.Kill()
}
