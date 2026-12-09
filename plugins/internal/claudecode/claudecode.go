package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/dounx/cat/plugins/internal/harness"
)

type Options struct {
	Bin            string
	Cwd            string
	ExtraDirs      []string
	PermissionMode string
	AllowedTools   []string
	Model          string
	SystemPrompt   string
	Env            []string
}

type Result struct {
	Text       string  `json:"text"`
	SessionID  string  `json:"session_id"`
	CostUSD    float64 `json:"cost_usd"`
	Turns      int     `json:"turns"`
	DurationMS int64   `json:"duration_ms"`
}

func Args(o Options, resume string) []string {
	return buildArgs(o, resume, false)
}

func buildArgs(o Options, resume string, stream bool) []string {
	args := []string{"-p"}
	if stream {
		args = append(args, "--output-format", "stream-json", "--verbose", "--include-partial-messages")
	} else {
		args = append(args, "--output-format", "json")
	}
	if len(o.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(o.AllowedTools, ","))
	}
	mode := o.PermissionMode
	if mode == "" {
		mode = "dontAsk"
	}
	args = append(args, "--permission-mode", mode)
	if o.Model != "" {
		args = append(args, "--model", o.Model)
	}
	if o.SystemPrompt != "" {
		args = append(args, "--append-system-prompt", o.SystemPrompt)
	}
	for _, dir := range o.ExtraDirs {
		if dir != "" {
			args = append(args, "--add-dir", dir)
		}
	}
	if resume != "" {
		args = append(args, "--resume", resume)
	}
	return args
}

func Run(ctx context.Context, o Options, prompt, resume string) (Result, error) {
	return RunStream(ctx, o, prompt, resume, nil)
}

func RunStream(ctx context.Context, o Options, prompt, resume string, onProgress func(map[string]any)) (Result, error) {
	res, err := run(ctx, o, prompt, resume, onProgress)
	if err != nil && resume != "" && strings.Contains(strings.ToLower(err.Error()), "no conversation found") {
		return run(ctx, o, prompt, "", onProgress)
	}
	return res, err
}

func run(ctx context.Context, o Options, prompt, resume string, onProgress func(map[string]any)) (Result, error) {
	if onProgress == nil {
		stdout, stderr, runErr := harness.RunCLI(ctx, o.Bin, buildArgs(o, resume, false), o.Cwd, harness.PathEnv(o.Env...), prompt)
		return parseResult(stdout, stderr, runErr)
	}

	var (
		fullText      strings.Builder
		fullThinking  strings.Builder
		thinkingOpen  bool
		activeBlocks  = map[int]string{}
		toolNames     = map[int]string{}
		sawPartialTxt bool
	)

	finishThinking := func() {
		if !thinkingOpen {
			return
		}
		thinkingOpen = false
		onProgress(map[string]any{
			"step": map[string]any{
				"id":    "thinking",
				"kind":  "thinking",
				"title": "完成推理思考",
				"state": "done",
			},
		})
	}

	stdout, stderr, runErr := harness.StreamCLI(ctx, o.Bin, buildArgs(o, resume, true), o.Cwd, harness.PathEnv(o.Env...), prompt, func(line []byte) {
		if len(line) == 0 || line[0] != '{' {
			return
		}
		var env struct {
			Type    string `json:"type"`
			Subtype string `json:"subtype"`
			Model   string `json:"model"`
			Event   *struct {
				Type         string `json:"type"`
				Index        int    `json:"index"`
				ContentBlock *struct {
					Type string `json:"type"`
					Name string `json:"name"`
				} `json:"content_block"`
				Delta *struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
				} `json:"delta"`
			} `json:"event"`
			Message *struct {
				Content []struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
					Name     string `json:"name"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &env) != nil {
			return
		}
		switch env.Type {
		case "system":
			if env.Subtype == "init" {
				step := map[string]any{
					"id":    "init",
					"kind":  "status",
					"title": "已连接 Claude",
					"state": "done",
				}
				if env.Model != "" {
					step["detail"] = env.Model
				}
				onProgress(map[string]any{
					"status": "正在思考并生成规则…",
					"step":   step,
				})
			}
		case "stream_event":
			if env.Event == nil {
				return
			}
			switch env.Event.Type {
			case "content_block_start":
				if env.Event.ContentBlock == nil {
					return
				}
				switch env.Event.ContentBlock.Type {
				case "thinking":
					activeBlocks[env.Event.Index] = "thinking"
					thinkingOpen = true
					onProgress(map[string]any{
						"status": "正在深度思考…",
						"step": map[string]any{
							"id":    "thinking",
							"kind":  "thinking",
							"title": "正在深度思考",
							"state": "running",
						},
					})
				case "tool_use":
					finishThinking()
					name := env.Event.ContentBlock.Name
					if name == "" {
						name = "tool"
					}
					activeBlocks[env.Event.Index] = "tool_use"
					toolNames[env.Event.Index] = name
					onProgress(map[string]any{
						"status": "正在调用工具 " + name + "…",
						"step": map[string]any{
							"id":    fmt.Sprintf("tool-%d", env.Event.Index),
							"kind":  "tool",
							"title": "调用工具 " + name,
							"state": "running",
						},
					})
				case "text":
					finishThinking()
					activeBlocks[env.Event.Index] = "text"
				}
			case "content_block_delta":
				if env.Event.Delta == nil {
					return
				}
				switch env.Event.Delta.Type {
				case "thinking_delta":
					if env.Event.Delta.Thinking != "" {
						fullThinking.WriteString(env.Event.Delta.Thinking)
						onProgress(map[string]any{
							"thinking":       fullThinking.String(),
							"thinking_delta": env.Event.Delta.Thinking,
							"status":         "正在深度思考…",
						})
					}
				case "text_delta":
					if env.Event.Delta.Text != "" {
						finishThinking()
						sawPartialTxt = true
						fullText.WriteString(env.Event.Delta.Text)
						onProgress(map[string]any{
							"text":  fullText.String(),
							"delta": env.Event.Delta.Text,
						})
					}
				}
			case "content_block_stop":
				kind := activeBlocks[env.Event.Index]
				delete(activeBlocks, env.Event.Index)
				switch kind {
				case "thinking":
					finishThinking()
				case "tool_use":
					name := toolNames[env.Event.Index]
					delete(toolNames, env.Event.Index)
					if name == "" {
						name = "tool"
					}
					onProgress(map[string]any{
						"step": map[string]any{
							"id":    fmt.Sprintf("tool-%d", env.Event.Index),
							"kind":  "tool",
							"title": "调用工具 " + name,
							"state": "done",
						},
					})
				}
			}
		case "assistant":
			if sawPartialTxt || env.Message == nil {
				return
			}
			for i, b := range env.Message.Content {
				switch b.Type {
				case "thinking":
					if b.Thinking != "" && fullThinking.Len() == 0 {
						fullThinking.WriteString(b.Thinking)
						onProgress(map[string]any{
							"thinking":       fullThinking.String(),
							"thinking_delta": b.Thinking,
						})
					}
				case "tool_use":
					if b.Name != "" {
						onProgress(map[string]any{
							"status": "正在调用工具 " + b.Name + "…",
							"step": map[string]any{
								"id":    fmt.Sprintf("assistant-tool-%d", i),
								"kind":  "tool",
								"title": "调用工具 " + b.Name,
								"state": "done",
							},
						})
					}
				case "text":
					if b.Text != "" {
						finishThinking()
						fullText.WriteString(b.Text)
						onProgress(map[string]any{
							"text":  fullText.String(),
							"delta": b.Text,
						})
					}
				}
			}
		}
	})
	finishThinking()
	return parseResult(stdout, stderr, runErr)
}

func parseResult(stdout, stderr []byte, runErr error) (Result, error) {
	var out struct {
		Type       string  `json:"type"`
		IsError    bool    `json:"is_error"`
		Result     string  `json:"result"`
		SessionID  string  `json:"session_id"`
		TotalCost  float64 `json:"total_cost_usd"`
		NumTurns   int     `json:"num_turns"`
		DurationMS int64   `json:"duration_ms"`
		Subtype    string  `json:"subtype"`
	}
	if err := json.Unmarshal(lastJSONLine(stdout), &out); err != nil || out.Type != "result" {
		if runErr != nil {
			detail := harness.Tail(string(stderr), 400)
			if detail == "" {
				detail = harness.Tail(string(stdout), 400)
			}
			return Result{}, fmt.Errorf("Claude Desktop 运行失败：%v %s", runErr, detail)
		}
		return Result{}, errors.New("无法解析 Claude Desktop 的输出：" + harness.Tail(string(stdout), 300))
	}
	res := Result{Text: out.Result, SessionID: out.SessionID, CostUSD: out.TotalCost, Turns: out.NumTurns, DurationMS: out.DurationMS}
	if out.IsError {
		msg := out.Result
		if msg == "" {
			msg = out.Subtype
		}
		return res, errors.New("Claude Desktop：" + msg)
	}
	return res, nil
}

func lastJSONLine(b []byte) []byte {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "{") {
			return []byte(l)
		}
	}
	return b
}

func Version(ctx context.Context, bin string) (string, error) {
	out, _, err := harness.RunCLI(ctx, bin, []string{"--version"}, "", harness.PathEnv(), "")
	return strings.TrimSpace(string(out)), err
}
