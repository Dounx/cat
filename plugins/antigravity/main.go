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

func resolveOptions(bin string, h *cat.Host, p map[string]any) (options, error) {
	cwdArg := harness.Str(p, "cwd")
	if cwdArg == "" {
		cwdArg = harness.Str(h.Config, "cwd")
	}
	cwd, err := harness.EnsureDir(cwdArg, h.DataDir)
	if err != nil {
		return options{}, err
	}
	mode := harness.Str(p, "permission_mode")
	if mode == "" {
		mode = harness.Str(h.Config, "permission_mode")
	}
	switch mode {
	case "":
		mode = "read-only"
	case "read-only", "accept-edits", "auto", "bypass":
	default:
		return options{}, errors.New("未知的权限模式：" + mode)
	}
	effort := harness.Str(p, "effort")
	if effort == "" {
		effort = harness.Str(h.Config, "effort")
	}
	switch effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		return options{}, errors.New("未知的推理深度：" + effort)
	}
	model := harness.Str(p, "model")
	if model == "" {
		model = harness.Str(h.Config, "model")
	}
	agent := harness.Str(p, "agent")
	if agent == "" {
		agent = harness.Str(h.Config, "agent")
	}
	return options{
		bin:            bin,
		cwd:            cwd,
		permissionMode: mode,
		model:          model,
		effort:         effort,
		agent:          agent,
		systemPrompt:   harness.JoinPrompt(harness.Str(h.Config, "system_prompt"), harness.Str(p, "system_prompt")),
	}, nil
}

func version(ctx context.Context, bin string) (string, error) {
	vctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, _, err := harness.RunCLI(vctx, bin, []string{"--version"}, "", harness.PathEnv(), "")
	return strings.TrimSpace(string(out)), err
}

func parseModels(stdout []byte) []cat.Option {
	var opts []cat.Option
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasSuffix(line, "...") || strings.HasSuffix(line, "…") {
			continue
		}
		var slug, title string
		if s, t, ok := strings.Cut(line, "\t"); ok {
			slug = strings.TrimSpace(s)
			title = strings.TrimSpace(t)
		} else {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			slug = fields[0]
			if len(fields) > 1 {
				title = strings.Join(fields[1:], " ")
			}
		}
		if slug == "" || strings.HasPrefix(slug, "-") || strings.Contains(slug, ":") || seen[slug] {
			continue
		}
		seen[slug] = true
		if title == "" {
			title = slug
		}
		opts = append(opts, cat.Option{Value: slug, Title: title, Note: slug})
	}
	return opts
}

func listModels(ctx context.Context, bin string) ([]cat.Option, error) {
	lctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, stderr, err := harness.RunCLI(lctx, bin, []string{"models"}, "", harness.PathEnv(), "")
	if err != nil {
		detail := harness.Tail(string(stderr), 200)
		if detail != "" {
			return nil, errors.New("无法拉取模型列表：" + detail)
		}
		return nil, errors.New("无法拉取模型列表：" + err.Error())
	}
	return parseModels(out), nil
}

func parseAgents(stdout []byte) []cat.Option {
	var opts []cat.Option
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasSuffix(line, "...") || strings.HasSuffix(line, "…") {
			continue
		}
		name, title, hasTab := strings.Cut(line, "\t")
		name = strings.TrimSpace(name)
		title = strings.TrimSpace(title)
		if !hasTab {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			name = fields[0]
			if len(fields) > 1 {
				title = strings.Join(fields[1:], " ")
			}
		}
		if name == "" || strings.HasPrefix(name, "-") || strings.Contains(name, ":") || seen[name] {
			continue
		}
		seen[name] = true
		if title == "" {
			title = name
		}
		opts = append(opts, cat.Option{Value: name, Title: title, Note: name})
	}
	return opts
}

func listAgents(ctx context.Context, bin string) ([]cat.Option, error) {
	lctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, stderr, err := harness.RunCLI(lctx, bin, []string{"agents"}, "", harness.PathEnv(), "")
	if err != nil {
		detail := harness.Tail(string(stderr), 200)
		if detail != "" {
			return nil, errors.New("无法拉取智能体列表：" + detail)
		}
		return nil, errors.New("无法拉取智能体列表：" + err.Error())
	}
	return parseAgents(out), nil
}

func New() cat.Plugin {
	var (
		bin   string
		locks harness.Locks
	)
	return cat.Plugin{
		Options: func(ctx context.Context, _ *cat.Host, _, field string) ([]cat.Option, error) {
			if bin == "" {
				return nil, nil
			}
			switch field {
			case "model":
				return listModels(ctx, bin)
			case "agent":
				return listAgents(ctx, bin)
			default:
				return nil, nil
			}
		},
		Start: func(ctx context.Context, h *cat.Host) (err error) {
			bin, err = findAgy(harness.Str(h.Config, "bin"))
			if err != nil {
				return errors.New(err.Error() + "。请先安装官方 Antigravity CLI：" + installURL)
			}
			v, err := version(ctx, bin)
			if err != nil {
				return errors.New("无法运行 agy 命令：" + err.Error())
			}
			h.Log("info", "Antigravity CLI %s", v)
			return nil
		},
		Actions: map[string]cat.ActionFunc{
			"chat": func(ctx context.Context, h *cat.Host, p map[string]any, actx cat.ActionContext) (any, error) {
				prompt := harness.Str(p, "prompt")
				if prompt == "" {
					return nil, errors.New("提示词为空")
				}
				o, err := resolveOptions(bin, h, p)
				if err != nil {
					return nil, err
				}
				key := harness.SessionKey(p, actx)
				defer locks.Lock(key)()
				resume := ""
				if key != "" && p["new_session"] != true {
					resume, _ = h.StateGet("session:" + key)
				}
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
				if o.systemPrompt != "" {
					first = o.systemPrompt + "\n\n" + prompt
				}
				var res result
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
	if b := harness.Str(s.Existing, "bin"); b != "" {
		cfg["bin"] = b
	}
	for {
		s.Progress("正在检测 Antigravity CLI…", -1)
		bin, err := findAgy(harness.Str(cfg, "bin"))
		if err == nil {
			v, verr := version(ctx, bin)
			if verr == nil {
				s.Show(cat.Step{
					Kind:        cat.StepInfo,
					Title:       "已找到 Antigravity CLI " + v,
					Description: "在规则里添加一个动作，目标选这个实例，动作选「对话」。工作目录、权限模式、模型等运行时参数在规则节点里设置。",
				})
				return cfg, nil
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
}
