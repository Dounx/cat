package main

import (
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

func findDsh(explicit string) (string, error) {
	bin, err := harness.FindBin("dsh", explicit)
	if err == nil || explicit != "" {
		return bin, err
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		"/Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh",
		filepath.Join(home, "Applications/DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh"),
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("没有找到 DeepSeek Harness（dsh 命令）。请先安装 DeepSeek Harness")
}

type dshOptions struct {
	bin, cwd, permission    string
	profile, model, dataDir string
}

type dshResult struct {
	Text      string `json:"text"`
	SessionID string `json:"session_id"`
}

func dshArgs(o dshOptions, session, patch string) []string {
	a := []string{"--profile", runProfile}
	if patch != "" {
		a = append(a, "--patch", patch)
	}
	a = append(a, "--json", "--approval-policy", "never")
	if o.permission != "" {
		a = append(a, "--permission-mode", o.permission)
	}
	if session != "" {
		a = append(a, "--session-id", session)
	}
	return append(a, "-")
}

func parseDsh(stdout []byte) (res dshResult, failure string) {
	for _, line := range bytes.Split(stdout, []byte("\n")) {
		var ev struct {
			Type      string `json:"type"`
			SessionID string `json:"sessionId"`
			Text      string `json:"text"`
			Reason    struct {
				Kind  string `json:"kind"`
				Error struct {
					Message string `json:"message"`
					Code    string `json:"code"`
				} `json:"error"`
			} `json:"reason"`
		}
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "session":
			res.SessionID = ev.SessionID
		case "final":
			res.Text = ev.Text
			if ev.SessionID != "" {
				res.SessionID = ev.SessionID
			}
			if ev.Reason.Kind == "error" {
				failure = ev.Reason.Error.Message
				switch ev.Reason.Error.Code {
				case "MISSING_CREDENTIAL":
					failure = "它要用的模型没有可用的密钥（" + ev.Reason.Error.Message + "）。请先在 DeepSeek Harness 里配置好模型与密钥，或在规则节点里选一个已经配好模型的档案"
				case "ACCOUNT_SIGN_IN_REQUIRED", "ACCOUNT_TOKEN_INVALID":
					failure = "尚未登录 DeepSeek 账号或登录已失效（" + ev.Reason.Error.Message + "）。请先在 DeepSeek Harness 里登录账号，或在规则节点里换一个已配置密钥的模型档案"
				}
				if failure == "" {
					failure = "运行出错"
				}
			}
		}
	}
	return res, failure
}

func runDsh(ctx context.Context, o dshOptions, prompt, session string) (dshResult, error) {
	return runDshStream(ctx, o, prompt, session, nil)
}

func runDshStream(ctx context.Context, o dshOptions, prompt, session string, onProgress func(map[string]any)) (dshResult, error) {
	patch, err := overlay(o.profile, o.model, o.dataDir)
	if err != nil {
		return dshResult{}, err
	}
	var stdout, stderr []byte
	var runErr error
	if onProgress == nil {
		stdout, stderr, runErr = harness.RunCLI(ctx, o.bin, dshArgs(o, session, patch), o.cwd, harness.PathEnv(), prompt)
	} else {
		var fullText, fullThinking strings.Builder
		stdout, stderr, runErr = harness.StreamCLI(ctx, o.bin, dshArgs(o, session, patch), o.cwd, harness.PathEnv(), prompt, func(line []byte) {
			if len(line) == 0 || line[0] != '{' {
				return
			}
			var ev struct {
				Type     string `json:"type"`
				Phase    string `json:"phase"`
				Text     string `json:"text"`
				Delta    string `json:"delta"`
				Thinking string `json:"thinking"`
				Name     string `json:"name"`
				ToolName string `json:"toolName"`
			}
			if json.Unmarshal(line, &ev) != nil {
				return
			}
			switch ev.Type {
			case "session":
				onProgress(map[string]any{
					"status": "已连接 DeepSeek Harness，正在思考…",
					"step": map[string]any{
						"id":    "session",
						"kind":  "status",
						"title": "已连接 DeepSeek Harness",
						"state": "done",
					},
				})
			case "status":
				if ev.Phase == "turn_start" {
					onProgress(map[string]any{
						"status": "正在推理思考…",
						"step": map[string]any{
							"id":    "turn",
							"kind":  "thinking",
							"title": "推理思考",
							"state": "running",
						},
					})
				}
			case "thinking", "reasoning":
				d := ev.Delta
				if d == "" {
					d = ev.Thinking
				}
				if d == "" {
					d = ev.Text
				}
				if d != "" {
					fullThinking.WriteString(d)
					onProgress(map[string]any{
						"thinking":       fullThinking.String(),
						"thinking_delta": d,
						"status":         "正在深度思考…",
					})
				}
			case "tool_start", "tool_call":
				name := ev.ToolName
				if name == "" {
					name = ev.Name
				}
				if name == "" {
					name = "tool"
				}
				onProgress(map[string]any{
					"status": "正在调用工具 " + name + "…",
					"step": map[string]any{
						"id":    "tool-" + name,
						"kind":  "tool",
						"title": "调用工具 " + name,
						"state": "running",
					},
				})
			case "tool_end", "tool_result":
				name := ev.ToolName
				if name == "" {
					name = ev.Name
				}
				if name == "" {
					name = "tool"
				}
				onProgress(map[string]any{
					"step": map[string]any{
						"id":    "tool-" + name,
						"kind":  "tool",
						"title": "调用工具 " + name,
						"state": "done",
					},
				})
			case "text", "delta", "assistant_delta":
				d := ev.Delta
				if d == "" {
					d = ev.Text
				}
				if d != "" {
					fullText.WriteString(d)
					onProgress(map[string]any{
						"text":  fullText.String(),
						"delta": d,
					})
				}
			case "final":
				onProgress(map[string]any{
					"step": map[string]any{
						"id":    "turn",
						"kind":  "thinking",
						"title": "完成推理思考",
						"state": "done",
					},
				})
			}
		})
	}
	res, failure := parseDsh(stdout)
	if failure != "" {
		return res, errors.New("DeepSeek Harness：" + failure)
	}
	if runErr != nil {
		return res, errors.New("DeepSeek Harness 运行失败：" + runErr.Error() + " " + harness.Tail(string(stderr), 400))
	}
	if strings.TrimSpace(res.Text) == "" {
		return res, errors.New("DeepSeek Harness 没有返回内容 " + harness.Tail(string(stderr), 300))
	}
	return res, nil
}

func New() cat.Plugin {
	var (
		bin   string
		locks harness.Locks
	)
	return cat.Plugin{
		Start: func(ctx context.Context, h *cat.Host) (err error) {
			bin, err = findDsh(harness.Str(h.Config, "bin"))
			return err
		},
		Options: func(ctx context.Context, h *cat.Host, _, field string) ([]cat.Option, error) {
			if field == "harness_profile" {
				var opts []cat.Option
				for _, p := range listProfiles() {
					title := p.name + "（" + p.provider + " · " + p.model + "）"
					if p.model == "" {
						title = p.name + "（DeepSeek Harness 默认配置）"
					}
					opts = append(opts, cat.Option{Value: p.name, Title: title, Note: p.name})
				}
				return opts, nil
			}
			if field != "model" {
				return nil, nil
			}
			var declared []dshModel
			if legacyProfile := harness.Str(h.Config, "harness_profile"); legacyProfile != "" {
				entries, _ := modelEntries(legacyProfile)
				declared = declaredModels(entries)
			} else {
				declared = allDeclaredModels()
			}
			var opts []cat.Option
			for _, m := range declared {
				opts = append(opts, cat.Option{Value: m.provider + "/" + m.id, Title: m.name, Note: m.provider + "/" + m.id})
			}
			return opts, nil
		},
		Actions: map[string]cat.ActionFunc{
			"chat": func(ctx context.Context, h *cat.Host, p map[string]any, actx cat.ActionContext) (any, error) {
				prompt := harness.Str(p, "prompt")
				if prompt == "" {
					return nil, errors.New("提示词为空")
				}
				key := harness.SessionKey(p, actx)
				defer locks.Lock(key)()
				sys := harness.JoinPrompt(harness.Str(h.Config, "system_prompt"), harness.Str(p, "system_prompt"))
				model := harness.Str(p, "model")
				cwdArg := harness.Str(p, "cwd")
				if cwdArg == "" {
					cwdArg = harness.Str(h.Config, "cwd")
				}
				cwd, err := harness.EnsureDir(cwdArg, h.DataDir)
				if err != nil {
					return nil, err
				}
				resume := ""
				if key != "" && p["new_session"] != true {
					resume, _ = h.StateGet("session:" + key)
				}
				first := prompt
				if sys != "" {
					first = sys + "\n\n" + prompt
				}
				profile := harness.Str(p, "harness_profile")
				if profile == "" {
					profile = harness.Str(h.Config, "harness_profile")
				}
				perm := harness.Str(p, "harness_permission")
				if perm == "" {
					perm = harness.Str(h.Config, "harness_permission")
				}
				o := dshOptions{
					bin:        bin,
					cwd:        cwd,
					permission: perm,
					profile:    profile,
					model:      model,
					dataDir:    h.DataDir,
				}
				var onProgress func(map[string]any)
				if actx.CanProgress() {
					onProgress = actx.Progress
				}
				var res dshResult
				if resume != "" {
					if res, err = runDshStream(ctx, o, prompt, resume, onProgress); err != nil && ctx.Err() == nil {
						h.Log("warn", "续接会话 %s 失败（%v），改为新开会话", resume, err)
						res, err = runDshStream(ctx, o, first, "", onProgress)
					}
				} else {
					res, err = runDshStream(ctx, o, first, "", onProgress)
				}
				if res.SessionID != "" && key != "" && err == nil {
					_ = h.StateSet("session:"+key, res.SessionID)
				}
				return res, err
			},
		},
		Setup: setup,
	}
}

func probeProfile() string {
	profiles := listProfiles()
	if len(profiles) <= 1 {
		return ""
	}
	chosen := profiles[0].name
	for _, p := range profiles {
		if p.name == "desktop" {
			return p.name
		}
	}
	return chosen
}

func setup(ctx context.Context, s *cat.Setup) (map[string]any, error) {
	cfg := map[string]any{}
	if b := harness.Str(s.Existing, "bin"); b != "" {
		cfg["bin"] = b
	}
	for {
		s.Progress("正在检测 DeepSeek Harness…", -1)
		dshBin, err := findDsh(harness.Str(cfg, "bin"))
		if err != nil {
			ok, aerr := s.Ask(ctx, cat.Step{
				Kind:        cat.StepConfirm,
				Title:       "没有找到 DeepSeek Harness",
				Description: err.Error() + "\n\n请先安装 DeepSeek Harness，然后点确认重新检测。",
			})
			if aerr != nil {
				return nil, aerr
			}
			if c, _ := ok["confirmed"].(bool); !c {
				return nil, cat.ErrCancelled
			}
			continue
		}
		cwd, err := harness.EnsureDir("", s.DataDir)
		if err != nil {
			return nil, err
		}
		s.Progress("正在让 DeepSeek Harness 试答一句…", -1)
		tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		_, err = runDsh(tctx, dshOptions{
			bin:     dshBin,
			cwd:     cwd,
			profile: probeProfile(),
			dataDir: s.DataDir,
		}, "只回复两个字：收到", "")
		cancel()
		if err != nil {
			ok, aerr := s.Ask(ctx, cat.Step{
				Kind:        cat.StepConfirm,
				Title:       "DeepSeek Harness 未就绪",
				Description: err.Error() + "\n\n请先在 DeepSeek Harness 中完成登录与模型配置，然后点确认重试。",
			})
			if aerr != nil {
				return nil, aerr
			}
			if c, _ := ok["confirmed"].(bool); !c {
				return nil, cat.ErrCancelled
			}
			continue
		}
		s.Show(cat.Step{
			Kind:        cat.StepInfo,
			Title:       "已连接 DeepSeek Harness",
			Description: "在规则里添加一个动作，目标选这个实例，动作选「对话」。模型、工作目录、权限预设与档案等运行时参数在规则节点里设置。",
		})
		return cfg, nil
	}
}
