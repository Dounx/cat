package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/dounx/cat/plugins/internal/claudecode"
	"github.com/dounx/cat/plugins/internal/harness"
	cat "github.com/dounx/cat/sdk/go"
)

func main() { cat.Run(New()) }

func resolveOptions(bin string, h *cat.Host, p map[string]any) (claudecode.Options, error) {
	cwdArg := harness.Str(p, "cwd")
	if cwdArg == "" {
		cwdArg = harness.Str(h.Config, "cwd")
	}
	cwd, err := harness.EnsureDir(cwdArg, h.DataDir)
	if err != nil {
		return claudecode.Options{}, err
	}
	var tools []string
	if _, set := p["allowed_tools"]; set {
		tools = harness.CommaList(p, "allowed_tools")
	} else if _, set := h.Config["allowed_tools"]; set {
		tools = harness.CommaList(h.Config, "allowed_tools")
	} else {
		tools = []string{"Read", "Glob", "Grep"}
	}
	mode := harness.Str(p, "permission_mode")
	if mode == "" {
		mode = harness.Str(h.Config, "permission_mode")
	}
	model := harness.Str(p, "model")
	if model == "" {
		model = harness.Str(h.Config, "model")
	}
	return claudecode.Options{
		Bin:            bin,
		Cwd:            cwd,
		AllowedTools:   tools,
		PermissionMode: mode,
		Model:          model,
		SystemPrompt:   harness.JoinPrompt(harness.Str(h.Config, "system_prompt"), harness.Str(p, "system_prompt")),
	}, nil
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
			return []cat.Option{
				{Value: "sonnet", Title: "Claude Sonnet（最新）", Note: "sonnet"},
				{Value: "opus", Title: "Claude Opus（最新）", Note: "opus"},
				{Value: "haiku", Title: "Claude Haiku（最新）", Note: "haiku"},
			}, nil
		},
		Start: func(ctx context.Context, h *cat.Host) (err error) {
			bin, err = harness.FindBin("claude", harness.Str(h.Config, "bin"))
			if err != nil {
				return errors.New(err.Error() + "。请先安装 Claude Desktop 用的 claude 命令：https://claude.com/claude-code")
			}
			vctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			v, err := claudecode.Version(vctx, bin)
			if err != nil {
				return errors.New("无法运行 claude 命令：" + err.Error())
			}
			h.Log("info", "Claude Desktop %s", v)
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
							o.ExtraDirs = append(o.ExtraDirs, dir)
						}
					}
					prompt += "\n\n附件文件：\n- " + strings.Join(files, "\n- ")
				}
				var onProgress func(map[string]any)
				if actx.CanProgress() {
					onProgress = actx.Progress
				}
				res, err := claudecode.RunStream(ctx, o, prompt, resume, onProgress)
				if res.SessionID != "" && key != "" {
					_ = h.StateSet("session:"+key, res.SessionID)
				}
				return res, err
			},
		},
		Setup: func(ctx context.Context, s *cat.Setup) (map[string]any, error) {
			return setup(ctx, s)
		},
	}
}

func setup(ctx context.Context, s *cat.Setup) (map[string]any, error) {
	cfg := map[string]any{}
	if b := harness.Str(s.Existing, "bin"); b != "" {
		cfg["bin"] = b
	}
	for {
		s.Progress("正在检测 Claude Desktop…", -1)
		bin, err := harness.FindBin("claude", harness.Str(cfg, "bin"))
		if err == nil {
			vctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			v, verr := claudecode.Version(vctx, bin)
			cancel()
			if verr == nil {
				s.Show(cat.Step{
					Kind:        cat.StepInfo,
					Title:       "已找到 Claude Desktop " + v,
					Description: "在规则里添加一个动作，目标选这个实例，动作选「对话」。工作目录、权限模式、允许的工具、模型等运行时参数在规则节点里设置。",
				})
				return cfg, nil
			}
			err = verr
		}
		ok, aerr := s.Ask(ctx, cat.Step{
			Kind: cat.StepConfirm, Title: "没有找到 Claude Desktop", URL: "https://claude.com/claude-code",
			Description: err.Error() + "\n\n请先安装 Claude Desktop 用的 claude 命令，并在终端里运行一次 claude 完成登录，然后点确认重新检测。",
		})
		if aerr != nil {
			return nil, aerr
		}
		if c, _ := ok["confirmed"].(bool); !c {
			return nil, cat.ErrCancelled
		}
	}
}
