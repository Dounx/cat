package sidecar

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Process struct {
	cmd       *exec.Cmd
	container string
	err       error

	Lines chan string
	Done  chan struct{}
}

func Start(cmd *exec.Cmd) (*Process, error) {
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	Isolate(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, Lines: make(chan string, 256), Done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		pw.Close()
	}()
	go func() {
		defer close(p.Done)
		defer close(p.Lines)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			select {
			case p.Lines <- sc.Text():
			default:
			}
		}
	}()
	return p, nil
}

func (p *Process) Stop() {
	if p == nil {
		return
	}
	if p.container != "" {
		_ = exec.Command("docker", "rm", "-f", p.container).Run()
	}
	KillTree(p.cmd)
	<-p.Done
}

func (p *Process) Wait() error {
	<-p.Done
	return p.err
}

func FreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func DockerReady() error {
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("没有找到 docker 命令。请先安装并启动 Docker（Docker Desktop、OrbStack 等）")
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		return errors.New("Docker 没有在运行，请先启动它：" + lastLine(out))
	}
	return nil
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func DockerImagePresent(image string) bool {
	return exec.Command("docker", "image", "inspect", image).Run() == nil
}

func DockerPull(ctx context.Context, image string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, "docker", "pull", image)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("拉取镜像 %s 失败：%w", image, err)
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if onLine != nil {
			onLine(sc.Text())
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("拉取镜像 %s 失败：%s", image, lastLine([]byte(stderr.String())))
	}
	return nil
}

func ContainerName(prefix, dataDir string) string {
	if abs, err := filepath.Abs(dataDir); err == nil {
		dataDir = abs
	}
	sum := sha256.Sum256([]byte(dataDir))
	return prefix + "-" + hex.EncodeToString(sum[:6])
}

func DockerRun(name string, env []string, args ...string) (*Process, error) {
	_ = exec.Command("docker", "rm", "-f", name).Run()
	run := []string{"run", "--rm", "--name", name}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		run = append(run, "-e", k)
	}
	cmd := exec.Command("docker", append(run, args...)...)
	cmd.Env = append(os.Environ(), env...)
	p, err := Start(cmd)
	if err != nil {
		return nil, err
	}
	p.container = name
	return p, nil
}
