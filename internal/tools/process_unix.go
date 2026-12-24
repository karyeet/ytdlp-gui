//go:build linux || darwin

package tools

import (
	"errors"
	"os/exec"
	"strings"
	"syscall"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

const ExecutableSuffix = ""
const DownloaderSuffix = ""

func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func Stage(tools Paths, base string) (Paths, error) {
	if !validate.LocalPath(tools.YTDLP) || !validate.LocalPath(tools.Deno) {
		return Paths{}, errors.New("Invalid tool location.")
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
