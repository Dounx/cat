package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/dounx/cat/plugins/internal/harness"
	"github.com/dounx/cat/plugins/internal/openaichat"
	cat "github.com/dounx/cat/sdk/go"
)

const (
	defaultBase = "http://127.0.0.1:3425"
	secretMask  = "••••••••"
)

func main() { cat.Run(New()) }

type gateway struct {
	base string
	key  string
}

func readGateway(cfg map[string]any) gateway {
	base := strings.TrimRight(harness.Str(cfg, "base_url"), "/")
	base = strings.TrimSuffix(base, "/v1")
	if base == "" {
		base = defaultBase
	}
	key := harness.Str(cfg, "api_key")
	if key == secretMask {
		key = ""
	}
	return gateway{base: base, key: key}
}

func (g gateway) client(model string) *openaichat.Client {
	return &openaichat.Client{Base: g.base + "/v1", Key: g.key, Model: model, Keyless: true}
}

func (g gateway) get(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", g.base+path, nil)
	if err != nil {
		return fmt.Errorf("地址 %s 不对", g.base)
	}
	if g.key != "" {
		req.Header.Set("Authorization", "Bearer "+g.key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return g.unreachable(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return errors.New("Magpie 不接受这个网关密钥。在运行 Magpie 的机器上用 magpie gateway-key add <名字> 建一个，填到这里")
	case resp.StatusCode != 200:
		return fmt.Errorf("%s 返回了 %d，它看起来不是 Magpie", g.base, resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s 的回答看不懂，它看起来不是 Magpie", g.base)
	}
	return nil
}

func (g gateway) unreachable(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("连不上 %s 的 Magpie（%v）。请确认 Magpie 开着，或运行 magpie serve", g.base, err)
}

func (g gateway) probe(ctx context.Context) (string, error) {
	var out struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := g.get(ctx, "/", &out); err != nil {
		return "", err
	}
	if out.Name != "magpie" {
		return "", fmt.Errorf("%s 上的不是 Magpie", g.base)
	}
	return out.Version, nil
}

type model struct {
	ID    string `json:"id"`
	Name  string `json:"display_name"`
	Label string `json:"magpie_label"`
}

func (m model) name() string {
	if m.Label != "" {
		return m.Label
	}
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

func (g gateway) models(ctx context.Context) ([]model, error) {
	var out struct {
		Data []model `json:"data"`
	}
	if err := g.get(ctx, "/v1/models", &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func New() cat.Plugin {
	var (
		gw               gateway
		historyDir       string
		locks            harness.Locks
		legacyModel      string
		legacySystem     string
		legacyMaxHistory int
	)
	client := func(p map[string]any) (*openaichat.Client, error) {
		m := harness.Str(p, "model")
		if m == "" {
			m = legacyModel
		}
		if m == "" {
			return nil, errors.New("需要选一个模型")
		}
		return gw.client(m), nil
	}
	explain := func(ctx context.Context, err error) error {
		var ue *url.Error
		if errors.As(err, &ue) && ctx.Err() == nil {
			return gw.unreachable(err)
		}
		return err
	}
	return cat.Plugin{
		Options: func(ctx context.Context, _ *cat.Host, _, field string) ([]cat.Option, error) {
			if field != "model" {
				return nil, nil
			}
			models, err := gw.models(ctx)
			if err != nil {
				return nil, explain(ctx, err)
			}
			opts := make([]cat.Option, len(models))
			for i, m := range models {
				opts[i] = cat.Option{Value: m.ID, Title: m.name(), Note: m.ID}
			}
			return opts, nil
		},
		Start: func(_ context.Context, h *cat.Host) error {
			gw = readGateway(h.Config)
			legacyModel = harness.Str(h.Config, "model")
			legacySystem = harness.Str(h.Config, "system_prompt")
			legacyMaxHistory, _ = harness.Int(h.Config, "max_history")
			historyDir = filepath.Join(h.DataDir, "sessions")
			return nil
		},
		Actions: map[string]cat.ActionFunc{
			"chat": func(ctx context.Context, h *cat.Host, p map[string]any, actx cat.ActionContext) (any, error) {
				prompt := harness.Str(p, "prompt")
				if prompt == "" {
					return nil, errors.New("提示词为空")
				}
				c, err := client(p)
				if err != nil {
					return nil, err
				}
				key := harness.SessionKey(p, actx)
				defer locks.Lock(key)()
				sys := harness.JoinPrompt(legacySystem, harness.Str(p, "system_prompt"))
				maxHistory, ok := harness.Int(p, "max_history")
				if !ok {
					maxHistory = legacyMaxHistory
				}
				history := openaichat.History{Dir: historyDir, Max: maxHistory}
				var onEvent func(openaichat.StreamEvent)
				if actx.CanProgress() {
					onEvent = openaichat.ForwardProgress(actx.Progress, actx.Stream)
				}
				text, sid, usage, err := openaichat.ConverseStreamEvents(ctx, c, history, key, sys, prompt, cat.Files(p), p["new_session"] == true, onEvent)
				if err != nil {
					return nil, explain(ctx, err)
				}
				return map[string]any{"text": text, "session_id": sid, "model": c.Model, "usage": usage}, nil
			},
			"judge": func(ctx context.Context, h *cat.Host, p map[string]any, actx cat.ActionContext) (any, error) {
				prompt := harness.Str(p, "prompt")
				if prompt == "" {
					return nil, errors.New("提示词为空")
				}
				c, err := client(p)
				if err != nil {
					return nil, err
				}
				choices := harness.Choices(p)
				if len(choices) == 0 {
					choices = []string{"yes", "no"}
				}
				sys := harness.JoinPrompt(legacySystem, harness.Str(p, "system_prompt"))
				choice, reply, usage, err := openaichat.Pick(ctx, c, sys, prompt, choices)
				if err != nil {
					return nil, explain(ctx, err)
				}
				return map[string]any{"choice": choice, "text": reply, "model": c.Model, "usage": usage}, nil
			},
		},
		Setup: setup,
	}
}

func setup(ctx context.Context, s *cat.Setup) (map[string]any, error) {
	cfg := map[string]any{}
	for _, k := range []string{"base_url", "api_key"} {
		if v, ok := s.Existing[k]; ok {
			cfg[k] = v
		}
	}
	var (
		gw      gateway
		version string
		models  []model
	)
	for {
		gw = readGateway(cfg)
		s.Progress("正在查找 Magpie…", -1)
		var err error
		if version, err = gw.probe(ctx); err == nil {
			if models, err = gw.models(ctx); err == nil && len(models) == 0 {
				err = errors.New("这个 Magpie 里还没有能用的模型。先在 Magpie 里添加一个 provider 或登录一个订阅")
			}
		}
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		out, askErr := s.Ask(ctx, cat.Step{
			Kind: cat.StepForm, Title: "连接 Magpie", URL: "https://usemagpie.ai",
			Description: "⚠ " + err.Error() + "\n\nMagpie 开在这台机器上时，打开它再点下一步就行，地址不用改。",
			Values:      map[string]any{"base_url": gw.base},
			Schema: map[string]any{
				"type": "object", "x-order": []string{"base_url", "api_key"},
				"properties": map[string]any{
					"base_url": map[string]any{"type": "string", "title": "Magpie 地址"},
					"api_key":  map[string]any{"type": "string", "title": "网关密钥（可选）", "format": "password", "description": "连接本机的 Magpie 不需要。连接别的机器上的 Magpie 时，填在那边用 magpie gateway-key add 建的密钥。"},
				},
			},
		})
		if askErr != nil {
			return nil, askErr
		}
		for k, v := range out {
			cfg[k] = v
		}
	}
	cfg["base_url"] = gw.base
	title := "已连接 Magpie"
	if version != "" {
		title += " " + version
	}
	s.Show(cat.Step{
		Kind:        cat.StepInfo,
		Title:       title,
		Description: fmt.Sprintf("已找到 %s 的 Magpie，有 %d 个可用模型。在规则里添加一个动作，目标选这个实例，动作选「对话」；条件节点切到「模型判断」时也可以选它，并在规则节点里选择模型。", gw.base, len(models)),
	})
	return cfg, nil
}
