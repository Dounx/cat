package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/dounx/cat/plugins/internal/harness"
	"github.com/dounx/cat/plugins/internal/openaichat"
	cat "github.com/dounx/cat/sdk/go"
)

func main() { cat.Run(New()) }

func listModels(ctx context.Context, base, key string) ([]cat.Option, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+"/models", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.New("无法拉取模型列表：" + err.Error())
	}
	defer resp.Body.Close()
	var out struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out) != nil {
		return nil, errors.New("接口没有给出模型列表")
	}
	opts := make([]cat.Option, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID == "" {
			continue
		}
		title := m.Name
		if title == "" {
			title = m.ID
		}
		opts = append(opts, cat.Option{Value: m.ID, Title: title, Note: m.ID})
	}
	return opts, nil
}

func New() cat.Plugin {
	var (
		base             string
		apiKey           string
		historyDir       string
		locks            harness.Locks
		legacyModel      string
		legacySystem     string
		legacyMaxHistory int
	)
	resolveClient := func(p map[string]any) (*openaichat.Client, error) {
		model := harness.Str(p, "model")
		if model == "" {
			model = legacyModel
		}
		if model == "" {
			return nil, errors.New("需要填写模型")
		}
		return &openaichat.Client{Base: base, Key: apiKey, Model: model}, nil
	}
	return cat.Plugin{
		Options: func(ctx context.Context, _ *cat.Host, _, field string) ([]cat.Option, error) {
			if field != "model" {
				return nil, nil
			}
			return listModels(ctx, base, apiKey)
		},
		Start: func(_ context.Context, h *cat.Host) error {
			base = harness.Str(h.Config, "base_url")
			if base == "" {
				base = "https://api.openai.com/v1"
			}
			apiKey = harness.Str(h.Config, "api_key")
			if apiKey == "" {
				return errors.New("需要填写 API Key")
			}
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
				client, err := resolveClient(p)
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
				text, sid, usage, err := openaichat.ConverseStreamEvents(ctx, client, history, key, sys, prompt, cat.Files(p), p["new_session"] == true, onEvent)
				if err != nil {
					return nil, err
				}
				return map[string]any{"text": text, "session_id": sid, "model": client.Model, "usage": usage}, nil
			},
			"judge": func(ctx context.Context, h *cat.Host, p map[string]any, actx cat.ActionContext) (any, error) {
				prompt := harness.Str(p, "prompt")
				if prompt == "" {
					return nil, errors.New("提示词为空")
				}
				client, err := resolveClient(p)
				if err != nil {
					return nil, err
				}
				choices := harness.Choices(p)
				if len(choices) == 0 {
					choices = []string{"yes", "no"}
				}
				sys := harness.JoinPrompt(legacySystem, harness.Str(p, "system_prompt"))
				choice, reply, usage, err := openaichat.Pick(ctx, client, sys, prompt, choices)
				if err != nil {
					return nil, err
				}
				return map[string]any{"choice": choice, "text": reply, "model": client.Model, "usage": usage}, nil
			},
		},
	}
}
