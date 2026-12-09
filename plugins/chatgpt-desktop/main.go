package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dounx/cat/plugins/internal/harness"
	cat "github.com/dounx/cat/sdk/go"
)

func main() { cat.Run(New()) }

const installURL = "https://learn.chatgpt.com/docs/app"

func findCodex(explicit string) (string, error) {
	bin, err := harness.FindBin("codex", explicit)
	if err == nil || explicit != "" {
		return bin, err
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
		filepath.Join(home, "Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex"),
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("没有找到 ChatGPT Desktop（codex 命令）")
}

type options struct {
	bin, cwd, sandbox, model, systemPrompt string
}

type result struct {
	Text      string         `json:"text"`
	SessionID string         `json:"session_id"`
	Usage     map[string]any `json:"usage,omitempty"`
}

func args(o options, resume, lastMessageFile string) []string {
	a := []string{"exec"}
	if resume != "" {
		a = append(a, "resume")
	}
	a = append(a, "--json", "--skip-git-repo-check", "-c", `sandbox_mode="`+o.sandbox+`"`, "-o", lastMessageFile)
	if o.model != "" {
		a = append(a, "-m", o.model)
	}
	if resume != "" {
		a = append(a, resume)
	}
	return append(a, "-")
}

func parse(stdout []byte) (res result, failure string) {
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var ev struct {
			Type     string         `json:"type"`
			ThreadID string         `json:"thread_id"`
			Message  string         `json:"message"`
			Usage    map[string]any `json:"usage"`
			Error    struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "thread.started":
			res.SessionID = ev.ThreadID
		case "item.completed":
			if ev.Item.Type == "agent_message" {
				res.Text = ev.Item.Text
			}
		case "turn.completed":
			res.Usage = ev.Usage
		case "turn.failed":
			failure = ev.Error.Message
		case "error":
			failure = ev.Message
		}
	}
	return res, failure
}

func listCodexModels() []cat.Option {
	base := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
		base = filepath.Join(home, ".codex")
	}
	raw, err := os.ReadFile(filepath.Join(base, "models_cache.json"))
	if err != nil {
		return nil
	}
	var cache struct {
		Models []struct {
			Slug        string `json:"slug"`
			DisplayName string `json:"display_name"`
			Visibility  string `json:"visibility"`
		} `json:"models"`
	}
	if json.Unmarshal(raw, &cache) != nil {
		return nil
	}
	opts := make([]cat.Option, 0, len(cache.Models))
	seen := map[string]bool{}
	for _, m := range cache.Models {
		slug := strings.TrimSpace(m.Slug)
		if slug == "" || m.Visibility == "hide" || seen[slug] {
			continue
		}
		seen[slug] = true
		title := strings.TrimSpace(m.DisplayName)
		if title == "" {
			title = slug
		}
		opts = append(opts, cat.Option{Value: slug, Title: title, Note: slug})
	}
	return opts
}

func run(ctx context.Context, o options, prompt, resume string) (result, error) {
	return runStream(ctx, o, prompt, resume, nil)
}

func runStream(ctx context.Context, o options, prompt, resume string, onProgress func(map[string]any)) (result, error) {
	tmp, err := os.CreateTemp("", "cat-codex-*.txt")
	if err != nil {
		return result{}, err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	var stdout, stderr []byte
	var runErr error
	if onProgress == nil {
		stdout, stderr, runErr = harness.RunCLI(ctx, o.bin, args(o, resume, tmp.Name()), o.cwd, harness.PathEnv(), prompt)
	} else {
		var fullThinking strings.Builder
		stdout, stderr, runErr = harness.StreamCLI(ctx, o.bin, args(o, resume, tmp.Name()), o.cwd, harness.PathEnv(), prompt, func(line []byte) {
			if len(line) == 0 || line[0] != '{' {
				return
			}
			var ev struct {
				Type string `json:"type"`
				Item struct {
					ID      string `json:"id"`
					Type    string `json:"type"`
					Text    string `json:"text"`
					Command string `json:"command"`
					Query   string `json:"query"`
					Tool    string `json:"tool"`
					Status  string `json:"status"`
				} `json:"item"`
			}
			if json.Unmarshal(line, &ev) != nil {
				return
			}
			switch ev.Type {
			case "thread.started":
				onProgress(map[string]any{
					"status": "已连接 ChatGPT Desktop，正在分析需求…",
					"step": map[string]any{
						"id":    "thread",
						"kind":  "status",
						"title": "已连接 ChatGPT Desktop",
						"state": "done",
					},
				})
			case "turn.started":
				onProgress(map[string]any{
					"status": "正在推理思考…",
					"step": map[string]any{
						"id":    "turn",
						"kind":  "thinking",
						"title": "推理思考",
						"state": "running",
					},
				})
			case "item.started":
				stepID := ev.Item.ID
				if stepID == "" {
					stepID = "item-" + ev.Item.Type
				}
				switch ev.Item.Type {
				case "command_execution":
					onProgress(map[string]any{
						"status": "正在执行命令…",
						"step": map[string]any{
							"id":     stepID,
							"kind":   "tool",
							"title":  "执行命令",
							"detail": harness.TrimRunes(ev.Item.Command, 80),
							"state":  "running",
						},
					})
				case "mcp_tool_call":
					name := ev.Item.Tool
					if name == "" {
						name = "MCP 工具"
					}
					onProgress(map[string]any{
						"status": "正在调用工具 " + name + "…",
						"step": map[string]any{
							"id":    stepID,
							"kind":  "tool",
							"title": "调用工具 " + name,
							"state": "running",
						},
					})
				case "web_search":
					onProgress(map[string]any{
						"status": "正在联网检索…",
						"step": map[string]any{
							"id":     stepID,
							"kind":   "tool",
							"title":  "联网检索",
							"detail": harness.TrimRunes(ev.Item.Query, 80),
							"state":  "running",
						},
					})
				}
			case "item.completed":
				stepID := ev.Item.ID
				if stepID == "" {
					stepID = "item-" + ev.Item.Type
				}
				switch ev.Item.Type {
				case "reasoning":
					if ev.Item.Text != "" {
						if fullThinking.Len() > 0 {
							fullThinking.WriteString("\n\n")
						}
						fullThinking.WriteString(ev.Item.Text)
						onProgress(map[string]any{
							"thinking":       fullThinking.String(),
							"thinking_delta": ev.Item.Text,
							"status":         "正在推理思考…",
						})
					}
				case "command_execution":
					state := "done"
					if ev.Item.Status == "failed" {
						state = "error"
					}
					onProgress(map[string]any{
						"step": map[string]any{
							"id":     stepID,
							"kind":   "tool",
							"title":  "执行命令",
							"detail": harness.TrimRunes(ev.Item.Command, 80),
							"state":  state,
						},
					})
				case "mcp_tool_call":
					name := ev.Item.Tool
					if name == "" {
						name = "MCP 工具"
					}
					state := "done"
					if ev.Item.Status == "failed" {
						state = "error"
					}
					onProgress(map[string]any{
						"step": map[string]any{
							"id":    stepID,
							"kind":  "tool",
							"title": "调用工具 " + name,
							"state": state,
						},
					})
				case "web_search":
					onProgress(map[string]any{
						"step": map[string]any{
							"id":     stepID,
							"kind":   "tool",
							"title":  "联网检索",
							"detail": harness.TrimRunes(ev.Item.Query, 80),
							"state":  "done",
						},
					})
				case "agent_message":
					if ev.Item.Text != "" {
						onProgress(map[string]any{
							"step": map[string]any{
								"id":    "turn",
								"kind":  "thinking",
								"title": "完成推理思考",
								"state": "done",
							},
						})
						onProgress(map[string]any{
							"text":  ev.Item.Text,
							"delta": ev.Item.Text,
						})
					}
				}
			}
		})
	}
	res, failure := parse(stdout)
	if resume != "" && res.SessionID == "" {
		res.SessionID = resume
	}
	if b, err := os.ReadFile(tmp.Name()); err == nil && len(bytes.TrimSpace(b)) > 0 {
		res.Text = string(b)
	}
	if failure != "" {
		return res, errors.New("ChatGPT Desktop：" + failure)
	}
	if runErr != nil {
		return res, errors.New("ChatGPT Desktop 运行失败：" + runErr.Error() + " " + harness.Tail(string(stderr), 400))
	}
	if strings.TrimSpace(res.Text) == "" {
		return res, errors.New("ChatGPT Desktop 没有返回内容")
	}
	return res, nil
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
	sandbox := harness.Str(p, "sandbox")
	if sandbox == "" {
		sandbox = harness.Str(h.Config, "sandbox")
	}
	switch sandbox {
	case "":
		sandbox = "read-only"
	case "read-only", "workspace-write", "danger-full-access":
	default:
		return options{}, errors.New("未知的沙箱模式：" + sandbox)
	}
	model := harness.Str(p, "model")
	if model == "" {
		model = harness.Str(h.Config, "model")
	}
	return options{
		bin:          bin,
		cwd:          cwd,
		sandbox:      sandbox,
		model:        model,
		systemPrompt: harness.JoinPrompt(harness.Str(h.Config, "system_prompt"), harness.Str(p, "system_prompt")),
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
		bin   string
		locks harness.Locks
	)
	return cat.Plugin{
		Options: func(_ context.Context, _ *cat.Host, _, field string) ([]cat.Option, error) {
			if field != "model" {
				return nil, nil
			}
			return listCodexModels(), nil
		},
		Start: func(ctx context.Context, h *cat.Host) (err error) {
			bin, err = findCodex(harness.Str(h.Config, "bin"))
			if err != nil {
				return errors.New(err.Error() + "。请先安装 ChatGPT Desktop：" + installURL)
			}
			v, err := version(ctx, bin)
			if err != nil {
				return errors.New("无法运行 codex 命令：" + err.Error())
			}
			h.Log("info", "%s", v)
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
				first := prompt
				if o.systemPrompt != "" {
					first = o.systemPrompt + "\n\n" + prompt
				}
				var onProgress func(map[string]any)
				if actx.CanProgress() {
					onProgress = actx.Progress
				}
				var res result
				if resume != "" {
					if res, err = runStream(ctx, o, prompt, resume, onProgress); err != nil && ctx.Err() == nil {
						h.Log("warn", "续接会话 %s 失败（%v），改为新开会话", resume, err)
						res, err = runStream(ctx, o, first, "", onProgress)
					}
				} else {
					res, err = runStream(ctx, o, first, "", onProgress)
				}
				if res.SessionID != "" && key != "" {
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
		s.Progress("正在检测 ChatGPT Desktop…", -1)
		bin, err := findCodex(harness.Str(cfg, "bin"))
		if err == nil {
			v, verr := version(ctx, bin)
			if verr == nil {
				s.Show(cat.Step{
					Kind:        cat.StepInfo,
					Title:       "已找到 " + v,
					Description: "在规则里添加一个动作，目标选这个实例，动作选「对话」。工作目录、沙箱、模型等运行时参数在规则节点里设置。",
				})
				return cfg, nil
			}
			err = verr
		}
		ok, aerr := s.Ask(ctx, cat.Step{
			Kind: cat.StepConfirm, Title: "没有找到 ChatGPT Desktop", URL: installURL,
			Description: err.Error() + "\n\n请先安装 ChatGPT Desktop 并登录，然后点确认重新检测。",
		})
		if aerr != nil {
			return nil, aerr
		}
		if c, _ := ok["confirmed"].(bool); !c {
			return nil, cat.ErrCancelled
		}
	}
}
