package update

import (
	"os"
	"os/exec"
	"strconv"
	"time"
)

const waitEnv = "CAT_WAIT_PID"

func Spawn(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), waitEnv+"="+strconv.Itoa(os.Getpid()))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func AwaitPredecessor() {
	pid, err := strconv.Atoi(os.Getenv(waitEnv))
	_ = os.Unsetenv(waitEnv)
	if err != nil || pid <= 0 {
		return
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		awaitExit(pid)
	}()
	select {
	case <-gone:
	case <-time.After(30 * time.Second):
	}
}
