package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dounx/cat/plugins/internal/claudecode"
	"github.com/dounx/cat/plugins/internal/harness"
	"github.com/dounx/cat/plugins/internal/openaichat"
	cat "github.com/dounx/cat/sdk/go"
)

const (
	defaultBase  = "https://api.deepseek.com"
	defaultModel = "deepseek-flash"
)

func main() { cat.Run(New()) }

func findDsh(explicit string) (string, error) {
	if bin, err := harness.FindBin("dsh", explicit); err == nil {
		return bin, nil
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
	return "", errors.New("没有找到 DeepSeek Harness（dsh 命令）。请先安装它，或改用 api 方式")
}

type dshOptions struct {
	bin, cwd, permission, key string
	profile, model, dataDir   string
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
				if ev.Reason.Error.Code == "MISSING_CREDENTIAL" {
					failure = "它要用的模型没有可用的密钥（" + ev.Reason.Error.Message + "）。请在规则节点里选一个已经配好模型的档案，或在接入配置里填写 DeepSeek 的 API Key"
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
	var env []string
	if o.key != "" {
		env = append(env, "DEEPSEEK_API_KEY="+o.key)
	}
	patch, err := overlay(o.profile, o.model, o.dataDir)
	if err != nil {
		return dshResult{}, err
	}
	stdout, stderr, runErr := harness.RunCLI(ctx, o.bin, dshArgs(o, session, patch), o.cwd, harness.PathEnv(env...), prompt)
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

type settings struct {
	key, base, model, mode string
}

func read(cfg map[string]any) settings {
	s := settings{
		key: harness.Str(cfg, "api_key"), base: strings.TrimRight(harness.Str(cfg, "api_base"), "/"),
		model: harness.Str(cfg, "model"), mode: harness.Str(cfg, "mode"),
	}
	if s.base == "" {
		s.base = defaultBase
	}
	if s.model == "" {
		s.model = defaultModel
	}
	if s.mode == "" {
		s.mode = "harness"
	}
	return s
}

func claudeEnv(s settings) []string {
	return []string{
		"ANTHROPIC_BASE_URL=" + s.base + "/anthropic",
		"ANTHROPIC_AUTH_TOKEN=" + s.key,
		"ANTHROPIC_API_KEY=",
		"ANTHROPIC_MODEL=" + s.model,
		"ANTHROPIC_DEFAULT_OPUS_MODEL=" + s.model,
		"ANTHROPIC_DEFAULT_SONNET_MODEL=" + s.model,
		"ANTHROPIC_DEFAULT_HAIKU_MODEL=" + s.model,
	}
}

func apiModels(ctx context.Context, s settings) ([]cat.Option, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", s.base+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 DeepSeek：" + err.Error())
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil, errors.New("DeepSeek 没有给出模型列表")
	}
	opts := make([]cat.Option, len(out.Data))
	for i, m := range out.Data {
		opts[i] = cat.Option{Value: m.ID, Title: m.Name, Note: m.ID}
	}
	return opts, nil
}

func verifyKey(ctx context.Context, s settings) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", s.base+"/models", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New("无法连接 DeepSeek：" + err.Error())
	}
	resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errors.New("API Key 无效")
	}
	return nil
}

func New() cat.Plugin {
	var (
		s          settings
		bin        string
		historyDir string
		locks      harness.Locks
	)
	return cat.Plugin{
		Start: func(ctx context.Context, h *cat.Host) error {
			s = read(h.Config)
			if s.key == "" && s.mode != "harness" {
				return errors.New("缺少 API Key")
			}
			var err error
			switch s.mode {
			case "harness":
				bin, err = findDsh(harness.Str(h.Config, "bin"))
				if err != nil {
					return err
				}
			case "api":
				historyDir = filepath.Join(h.DataDir, "sessions")
			case "claude-desktop":
				bin, err = harness.FindBin("claude", harness.Str(h.Config, "bin"))
				if err != nil {
					return errors.New(err.Error() + "。这种方式需要先安装 Claude Desktop 用的 claude 命令：https://claude.com/claude-code")
				}
			default:
				return errors.New("未知的方式：" + s.mode)
			}
			return nil
		},
		Options: func(ctx context.Context, h *cat.Host, _, field string) ([]cat.Option, error) {
			if field == "harness_profile" {
				if s.mode != "harness" {
					return nil, nil
				}
				var opts []cat.Option
				for _, p := range listProfiles() {
					title := p.name + "（" + p.provider + " · " + p.model + "）"
					if p.model == "" {
						title = p.name + "（DeepSeek 官方模型，需要 API Key）"
					}
					opts = append(opts, cat.Option{Value: p.name, Title: title, Note: p.name})
				}
				return opts, nil
			}
			if field != "model" {
				return nil, nil
			}
			if s.mode != "harness" {
				return apiModels(ctx, s)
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
			if s.key != "" {
				official, err := apiModels(ctx, s)
				if err != nil && len(opts) == 0 {
					return nil, err
				}
				for _, o := range official {
					opts = append(opts, cat.Option{Value: "deepseek-official/" + o.Value, Title: o.Title, Note: "deepseek-official/" + o.Value})
				}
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
				if s.mode == "api" {
					if model == "" {
						model = s.model
					}
					maxHistory, ok := harness.Int(p, "max_history")
					if !ok {
						maxHistory, _ = harness.Int(h.Config, "max_history")
					}
					c := &openaichat.Client{Base: s.base, Key: s.key, Model: model}
					history := openaichat.History{Dir: historyDir, Max: maxHistory}
					var onProgress func(text, delta string)
					if actx.CanProgress() {
						onProgress = actx.Stream
					}
					text, sid, usage, err := openaichat.ConverseStream(ctx, c, history, key, sys, prompt, nil, p["new_session"] == true, onProgress)
					if err != nil {
						return nil, err
					}
					return map[string]any{"text": text, "session_id": sid, "usage": usage}, nil
				}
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
				if s.mode == "harness" {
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
						key:        s.key,
						profile:    profile,
						model:      model,
						dataDir:    h.DataDir,
					}
					var res dshResult
					if resume != "" {
						if res, err = runDsh(ctx, o, prompt, resume); err != nil && ctx.Err() == nil {
							h.Log("warn", "续接会话 %s 失败（%v），改为新开会话", resume, err)
							res, err = runDsh(ctx, o, first, "")
						}
					} else {
						res, err = runDsh(ctx, o, first, "")
					}
					if res.SessionID != "" && key != "" && err == nil {
						_ = h.StateSet("session:"+key, res.SessionID)
					}
					return res, err
				}
				if model == "" {
					model = s.model
				}
				with := s
				with.model = model
				var tools []string
				if _, set := p["allowed_tools"]; set {
					tools = harness.CommaList(p, "allowed_tools")
				} else if _, set := h.Config["allowed_tools"]; set {
					tools = harness.CommaList(h.Config, "allowed_tools")
				} else {
					tools = []string{"Read", "Glob", "Grep"}
				}
				permMode := harness.Str(p, "permission_mode")
				if permMode == "" {
					permMode = harness.Str(h.Config, "permission_mode")
				}
				o := claudecode.Options{
					Bin:            bin,
					Cwd:            cwd,
					AllowedTools:   tools,
					Model:          model,
					SystemPrompt:   sys,
					PermissionMode: permMode,
					Env:            claudeEnv(with),
				}
				res, err := claudecode.Run(ctx, o, prompt, resume)
				if res.SessionID != "" && key != "" {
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
	for _, k := range []string{"mode", "api_key", "api_base", "bin"} {
		if v, ok := s.Existing[k]; ok {
			cfg[k] = v
		}
	}
	dshBin, dshErr := findDsh(harness.Str(cfg, "bin"))
	problem := ""
	for {
		mode := harness.Str(cfg, "mode")
		if mode == "" {
			mode = "harness"
			if dshErr != nil {
				mode = "api"
			}
		}
		desc := "本机的 DeepSeek Harness：能用工具。"
		if dshErr != nil {
			desc += "（本机没有找到它）"
		} else {
			desc += "（已在本机找到）"
		}
		desc += "\n\nAPI Key 在 DeepSeek 开放平台创建；用 DeepSeek Harness 时，如果它自己已配置密钥可以留空。模型、工作目录、权限与档案等运行时参数在规则节点里设置。"
		if problem != "" {
			desc = "⚠ " + problem + "\n\n" + desc
		}
		out, err := s.Ask(ctx, cat.Step{
			Kind: cat.StepForm, Title: "连接 DeepSeek", Description: desc, URL: "https://platform.deepseek.com/api_keys",
			Values: map[string]any{"mode": mode},
			Schema: map[string]any{
				"type": "object", "x-order": []string{"mode", "api_key"},
				"properties": map[string]any{
					"mode":    map[string]any{"type": "string", "title": "方式", "enum": []string{"harness", "api", "claude-desktop"}, "x-enum-titles": []string{"本机的 DeepSeek Harness", "只调用 API（纯对话，不带工具）", "用 DeepSeek 模型驱动本机的 Claude Desktop"}},
					"api_key": map[string]any{"type": "string", "title": "API Key", "format": "password"},
				},
			},
		})
		if err != nil {
			return nil, err
		}
		for k, v := range out {
			cfg[k] = v
		}
		set := read(cfg)
		switch set.mode {
		case "harness":
			if dshErr != nil {
				problem = dshErr.Error()
				continue
			}
		case "claude-desktop":
			if _, err := harness.FindBin("claude", harness.Str(cfg, "bin")); err != nil {
				problem = err.Error() + "。请先安装 Claude Desktop 用的 claude 命令，或改用其他方式"
				continue
			}
		}
		if set.key == "" && set.mode != "harness" {
			problem = "这种方式需要填写 API Key"
			continue
		}
		if set.key != "" && set.key != "••••••••" {
			s.Progress("正在验证 API Key…", -1)
			if err := verifyKey(ctx, set); err != nil {
				problem = err.Error()
				continue
			}
		}
		if set.mode == "harness" && set.key != "••••••••" {
			cwd, err := harness.EnsureDir("", s.DataDir)
			if err != nil {
				problem = err.Error()
				continue
			}
			s.Progress("正在让 DeepSeek Harness 试答一句…", -1)
			tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			_, err = runDsh(tctx, dshOptions{
				bin:     dshBin,
				cwd:     cwd,
				key:     set.key,
				profile: probeProfile(),
				dataDir: s.DataDir,
			}, "只回复两个字：收到", "")
			cancel()
			if err != nil {
				problem = err.Error()
				continue
			}
		}
		s.Show(cat.Step{
			Kind:        cat.StepInfo,
			Title:       "已连接 DeepSeek（" + set.mode + "）",
			Description: "在规则里添加一个动作，目标选这个实例，动作选「对话」。模型、工作目录、权限与档案等运行时参数在规则节点里设置。",
		})
		return cfg, nil
	}
}
