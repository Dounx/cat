package harness

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	cat "github.com/dounx/cat/sdk/go"
)

func Str(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	if m[key] == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(m[key]))
}

func Int(m map[string]any, key string) (int, bool) {
	switch v := m[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

func JoinPrompt(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, "\n\n")
}

func Choices(p map[string]any) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if list, ok := p["choices"].([]any); ok {
		for _, c := range list {
			add(fmt.Sprint(c))
		}
		return out
	}
	for _, c := range strings.FieldsFunc(Str(p, "choices"), func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
		add(c)
	}
	return out
}

func List(m map[string]any, key string) []string {
	return strings.FieldsFunc(Str(m, key), func(r rune) bool { return r == ',' || r == '，' || r == ' ' || r == '\n' || r == '\t' })
}

func CommaList(m map[string]any, key string) []string {
	var out []string
	for _, item := range strings.FieldsFunc(Str(m, key), func(r rune) bool { return r == ',' || r == '，' || r == '\n' }) {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func SessionKey(p map[string]any, actx cat.ActionContext) string {
	if k := Str(p, "session_key"); k != "" {
		return k
	}
	if ev := actx.Event; ev != nil && ev.Conversation != nil && ev.Conversation.ID != "" {
		return ev.Source + ":" + ev.Conversation.ID
	}
	return ""
}

type Locks struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

func (l *Locks) Lock(key string) (unlock func()) {
	if key == "" {
		return func() {}
	}
	l.mu.Lock()
	if l.m == nil {
		l.m = map[string]*sync.Mutex{}
	}
	if l.m[key] == nil {
		l.m[key] = &sync.Mutex{}
	}
	k := l.m[key]
	l.mu.Unlock()
	k.Lock()
	return k.Unlock
}

func FindBin(name, explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", fmt.Errorf("找不到 %s", explicit)
		}
		return explicit, nil
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(home, ".local", "bin"), filepath.Join(home, ".claude", "local"),
		filepath.Join(home, ".bun", "bin"), filepath.Join(home, ".npm-global", "bin"),
		"/opt/homebrew/bin", "/usr/local/bin",
	}
	if runtime.GOOS == "windows" {
		dirs = append(dirs, filepath.Join(os.Getenv("APPDATA"), "npm"))
		name += ".cmd"
	}
	for _, d := range dirs {
		p := filepath.Join(d, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("没有找到 %s 命令", strings.TrimSuffix(name, ".cmd"))
}

func PathEnv(extra ...string) []string {
	home, _ := os.UserHomeDir()
	more := []string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(home, ".local", "bin"), filepath.Join(home, ".bun", "bin")}
	env := os.Environ()
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = kv + string(os.PathListSeparator) + strings.Join(more, string(os.PathListSeparator))
		}
	}
	return append(env, extra...)
}

func RunCLI(ctx context.Context, bin string, args []string, dir string, env []string, stdin string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	if ctx.Err() != nil {
		err = errors.New("已超时或被取消")
	}
	return out.Bytes(), errb.Bytes(), err
}

func StreamCLI(ctx context.Context, bin string, args []string, dir string, env []string, stdin string, onLine func(line []byte)) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	var out, errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return nil, nil, errors.New("已超时或被取消")
		}
		return nil, nil, err
	}
	br := bufio.NewReaderSize(pipe, 64<<10)
	for {
		line, rerr := br.ReadBytes('\n')
		if len(line) > 0 {
			out.Write(line)
			if onLine != nil {
				if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
					onLine(trimmed)
				}
			}
		}
		if rerr != nil {
			break
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		err = errors.New("已超时或被取消")
	}
	return out.Bytes(), errb.Bytes(), err
}

func Tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

func TrimRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

func EnsureDir(configured, dataDir string) (string, error) {
	dir := configured
	if strings.HasPrefix(dir, "~") {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
	}
	if dir == "" {
		dir = filepath.Join(dataDir, "workspace")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("工作目录不存在：%s", dir)
	}
	return dir, nil
}
