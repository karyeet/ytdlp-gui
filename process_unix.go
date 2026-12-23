//go:build linux || darwin

package main

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"
)

const executableSuffix = ""
const downloaderSuffix = ""

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func stageTools(tools toolset, base string) (toolset, error) {
	if !localPath(tools.ytdlp) || !localPath(tools.deno) {
		return toolset{}, errors.New("Invalid tool location.")
	}
	return tools, nil
}
func platformEnvironment(env []string) []string { return env }

func toolBin(cmd *exec.Cmd) string {
	for _, entry := range cmd.Env {
		if bin, ok := strings.CutPrefix(entry, "PATH="); ok {
			return bin
		}
	}
	return ""
}
