//go:build !windows

package update

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func Replace(exe string, args []string) error {
	return syscall.Exec(exe, append([]string{exe}, args...), os.Environ())
}

func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func awaitExit(pid int) {
	for {
		if err := syscall.Kill(pid, 0); err != nil && err != syscall.EPERM {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
