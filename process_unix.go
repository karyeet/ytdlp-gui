//go:build linux || darwin

package main

import (
	"os/exec"
	"syscall"
)

const executableSuffix = ""

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func stageTools(tools toolset, base string) (toolset, error) { return tools, nil }
