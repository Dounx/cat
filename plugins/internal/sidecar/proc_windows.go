//go:build windows

package sidecar

import (
	"os/exec"
	"strconv"
)

func Isolate(cmd *exec.Cmd) {}

func KillTree(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
}
