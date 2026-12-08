package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/dounx/cat/plugins/internal/harness"
	cat "github.com/dounx/cat/sdk/go"
)

func main() { cat.Run(New()) }

const (
	installURL          = "https://antigravity.google/docs/getting-started"
	readOnlySettings    = `{"agentMode":"","toolPermission":"request-review","allowNonWorkspaceAccess":false,"permissions":{"deny":["command(*)","write_file(*)","execute_url(*)","mcp(cat/*)"]}}`
	acceptEditsSettings = `{"toolPermission":"request-review","allowNonWorkspaceAccess":false,"permissions":{"deny":["command(*)","execute_url(*)","mcp(cat/*)"]}}`
)

func findAgy(explicit string) (string, error) {
	if explicit != "" {
		p := explicit
		if strings.HasPrefix(p, "~") {
			home, _ := os.UserHomeDir()
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			return "", fmt.Errorf("找不到 %s", explicit)
		}
		return p, nil
	}
	if p, err := exec.LookPath("agy"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	var candidates []string
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			candidates = append(candidates, filepath.Join(local, "agy", "bin", "agy.exe"))
		}
		candidates = append(candidates, filepath.Join(home, ".local", "bin", "agy.exe"))
	} else {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "agy"),
			"/opt/homebrew/bin/agy",
			"/usr/local/bin/agy",
		)
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("没有找到 Antigravity CLI（agy 命令）")
}

type options struct {
	bin            string
	cwd            string
	permissionMode string
	model          string
	effort         string
	agent          string
	systemPrompt   string
	extraDirs      []string
}

type result struct {
	Text       string         `json:"text"`
	SessionID  string         `json:"session_id"`
	Turns      int            `json:"turns,omitempty"`
	DurationMS int64          `json:"duration_ms,omitempty"`
	Usage      map[string]any `json:"usage,omitempty"`
}

func args(o options, resume string) []string {
	a := []string{"--input-format", "stream-json", "--output-format", "stream-json", "--disable-slash-commands"}
	switch o.permissionMode {
	case "", "read-only":
		a = append(a, "--settings", readOnlySettings)
	case "accept-edits":
		a = append(a, "--mode", "accept-edits", "--settings", acceptEditsSettings)
	case "auto":
		a = append(a, "--mode", "auto", "--sandbox")
	case "bypass":
		a = append(a, "--dangerously-skip-permissions")
	}
	if o.model != "" {
		a = append(a, "--model", o.model)
	}
	if o.effort != "" {
		a = append(a, "--effort", o.effort)
	}
	if o.agent != "" {
		a = append(a, "--agent", o.agent)
	}
	for _, dir := range o.extraDirs {
		if dir != "" {
			a = append(a, "--add-dir", dir)
		}
	}
	if resume != "" {
		a = append(a, "--conversation", resume)
	}
	return a
}

type streamUserMessage struct {
	Content string `json:"content"`
}

type streamUserEvent struct {
	Event   string            `json:"event"`
	Message streamUserMessage `json:"message"`
}

func encodePrompt(prompt string) (string, error) {
	b, err := json.Marshal(streamUserEvent{
		Event:   "user",
		Message: streamUserMessage{Content: prompt},
	})
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

type agyOutcome struct {
	ConversationID  string         `json:"conversation_id"`
	Status          string         `json:"status"`
	Response        string         `json:"response"`
	Error           string         `json:"error"`
	DurationSeconds float64        `json:"duration_seconds"`
	NumTurns        int            `json:"num_turns"`
	Usage           map[string]any `json:"usage"`
}

func parse(stdout []byte) (res result, status, failure string, ok bool) {
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var ev struct {
			Event          string      `json:"event"`
			ConversationID string      `json:"conversation_id"`
			Result         *agyOutcome `json:"result"`
		}
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if ev.Event == "init" && ev.ConversationID != "" {
			res.SessionID = ev.ConversationID
		}
		if ev.Event == "result" && ev.Result != nil {
			r := ev.Result
			ok = true
			status = r.Status
			failure = r.Error
			if r.ConversationID != "" {
				res.SessionID = r.ConversationID
			}
			res.Text = strings.TrimRight(r.Response, "\r\n")
			res.Turns = r.NumTurns
			res.DurationMS = int64(r.DurationSeconds * 1000)
			res.Usage = r.Usage
		}
	}
	return res, status, failure, ok
}

func run(ctx context.Context, o options, prompt, resume string) (result, error) {
	stdin, err := encodePrompt(prompt)
	if err != nil {
		return result{}, err
	}
	stdout, stderr, runErr := harness.RunCLI(ctx, o.bin, args(o, resume), o.cwd, harness.PathEnv(), stdin)
	res, status, failure, ok := parse(stdout)
	if resume != "" && res.SessionID == "" {
		res.SessionID = resume
	}
	if ok {
		if failure != "" || (status != "" && status != "SUCCESS") {
			msg := strings.TrimSpace(failure)
			if msg == "" {
				msg = status
			}
			return res, errors.New("Antigravity：" + msg)
		}
		if runErr != nil {
			detail := harness.Tail(string(stderr), 400)
			return res, errors.New("Antigravity 运行失败：" + runErr.Error() + " " + detail)
		}
		if strings.TrimSpace(res.Text) == "" {
			return res, errors.New("Antigravity 没有返回内容")
		}
		return res, nil
	}
	if runErr != nil {
		detail := harness.Tail(string(stderr), 400)
		if detail == "" {
			detail = harness.Tail(string(stdout), 400)
		}
		return res, fmt.Errorf("Antigravity 运行失败：%v %s", runErr, detail)
	}
	return res, errors.New("无法解析 Antigravity 的输出：" + harness.Tail(string(stdout), 300))
}

func isConversationNotFound(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "conversation") && strings.Contains(s, "not found")
}

func load(h *cat.Host) (options, error) {
	bin, err := findAgy(harness.Str(h.Config, "bin"))
	if err != nil {
		return options{}, errors.New(err.Error() + "。请先安装官方 Antigravity CLI：" + installURL)
	}
	cwd, err := harness.EnsureDir(harness.Str(h.Config, "cwd"), h.DataDir)
	if err != nil {
		return options{}, err
	}
	mode := harness.Str(h.Config, "permission_mode")
	switch mode {
	case "":
		mode = "read-only"
	case "read-only", "accept-edits", "auto", "bypass":
	default:
		return options{}, errors.New("未知的权限模式：" + mode)
	}
	effort := harness.Str(h.Config, "effort")
	switch effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		return options{}, errors.New("未知的推理深度：" + effort)
	}
	return options{
		bin:            bin,
		cwd:            cwd,
		permissionMode: mode,
		model:          harness.Str(h.Config, "model"),
		effort:         effort,
		agent:          harness.Str(h.Config, "agent"),
		systemPrompt:   harness.Str(h.Config, "system_prompt"),
	}, nil
}

func version(ctx context.Context, bin string) (string, error) {
	vctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, _, err := harness.RunCLI(vctx, bin, []string{"--version"}, "", harness.PathEnv(), "")
	return strings.TrimSpace(string(out)), err
}

func New() cat.Plugin {
	var (
		opts  options
		locks harness.Locks
	)
	return cat.Plugin{
		Start: func(ctx context.Context, h *cat.Host) (err error) {
			if opts, err = load(h); err != nil {
				return err
			}
			v, err := version(ctx, opts.bin)
			if err != nil {
				return errors.New("无法运行 agy 命令：" + err.Error())
			}
			h.Log("info", "Antigravity CLI %s，工作目录 %s", v, opts.cwd)
			return nil
		},
		Actions: map[string]cat.ActionFunc{
			"chat": func(ctx context.Context, h *cat.Host, p map[string]any, actx cat.ActionContext) (any, error) {
				prompt := harness.Str(p, "prompt")
				if prompt == "" {
					return nil, errors.New("提示词为空")
				}
				key := harness.SessionKey(p, actx)
				defer locks.Lock(key)()
				resume := ""
				if key != "" && p["new_session"] != true {
					resume, _ = h.StateGet("session:" + key)
				}
				o := opts
				if files := cat.Files(p); len(files) > 0 {
					seen := map[string]bool{}
					for _, fp := range files {
						dir := filepath.Dir(fp)
						if dir != "" && !seen[dir] {
							seen[dir] = true
							o.extraDirs = append(o.extraDirs, dir)
						}
					}
					prompt += "\n\n附件文件：\n- " + strings.Join(files, "\n- ")
				}
				first := prompt
				if sys := strings.TrimSpace(o.systemPrompt + "\n\n" + harness.Str(p, "system_prompt")); sys != "" {
					first = sys + "\n\n" + prompt
				}
				var res result
				var err error
				if resume != "" {
					res, err = run(ctx, o, prompt, resume)
					if err != nil && ctx.Err() == nil && isConversationNotFound(err) {
						h.Log("warn", "续接会话 %s 失败（%v），改为新开会话", resume, err)
						res, err = run(ctx, o, first, "")
					}
				} else {
					res, err = run(ctx, o, first, "")
				}
				if err == nil && res.SessionID != "" && key != "" {
					_ = h.StateSet("session:"+key, res.SessionID)
				}
				return res, err
			},
		},
		Setup: setup,
	}
}

func setup(ctx context.Context, s *cat.Setup) (map[string]any, error) {
	cfg := map[string]any{}
	for k, v := range s.Existing {
		cfg[k] = v
	}
	for {
		s.Progress("正在检测 Antigravity CLI…", -1)
		bin, err := findAgy(harness.Str(cfg, "bin"))
		if err == nil {
			v, verr := version(ctx, bin)
			if verr == nil {
				s.Show(cat.Step{Kind: cat.StepInfo, Title: "已找到 Antigravity CLI " + v})
				break
			}
			err = verr
		}
		ok, aerr := s.Ask(ctx, cat.Step{
			Kind: cat.StepConfirm, Title: "没有找到 Antigravity CLI", URL: installURL,
			Description: err.Error() + "\n\n请先安装官方 Antigravity CLI（agy 命令），并在终端里运行一次 agy 完成账号登录，然后点确认重新检测。\n\nCat 仅调用本机官方 agy 无头模式，不会读取或提取账号凭证。",
		})
		if aerr != nil {
			return nil, aerr
		}
		if c, _ := ok["confirmed"].(bool); !c {
			return nil, cat.ErrCancelled
		}
	}
	values := map[string]any{"permission_mode": "read-only"}
	for _, k := range []string{"cwd", "permission_mode"} {
		if v, ok := cfg[k]; ok {
			values[k] = v
		}
	}
	out, err := s.Ask(ctx, cat.Step{
		Kind: cat.StepForm, Title: "它能做什么",
		Description: "聊天消息会原样成为给 AI 的指令，所以默认使用只读权限，并通过会话级参数隔离，不修改本机 settings.json。",
		Values:      values,
		Schema: map[string]any{
			"type": "object", "x-order": []string{"cwd", "permission_mode"},
			"properties": map[string]any{
				"cwd": map[string]any{"type": "string", "title": "工作目录", "description": "留空使用实例自己的空目录。"},
				"permission_mode": map[string]any{
					"type":          "string",
					"title":         "权限模式",
					"enum":          []string{"read-only", "accept-edits", "auto", "bypass"},
					"x-enum-titles": []string{"只读（推荐）", "可以改工作目录里的文件", "由 Antigravity 自动判断（沙箱内运行）", "不做任何限制（危险）"},
					"default":       "read-only",
					"description":   "「不做任何限制」只在你完全信任能触发它的人时使用。",
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}
	for k, v := range out {
		cfg[k] = v
	}
	if _, err := harness.EnsureDir(harness.Str(cfg, "cwd"), s.DataDir); err != nil {
		return nil, err
	}
	return cfg, nil
}
