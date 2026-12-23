package main

import (
	"context"
	"os/exec"
)

func startTool(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	configureProcess(cmd)
	return cmd.Wait, cmd.Start()
}
