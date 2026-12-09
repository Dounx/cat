package openaichat

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type Client struct {
	Base    string
	Key     string
	Model   string
	HTTP    *http.Client
	Keyless bool
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type StreamEvent struct {
	Text          string
	Delta         string
	Thinking      string
	ThinkingDelta string
}

func ForwardProgress(progress func(map[string]any), stream func(text, delta string)) func(StreamEvent) {
	startedThinking := false
	thinkingDone := false
	return func(ev StreamEvent) {
		if ev.Thinking != "" || ev.ThinkingDelta != "" {
			if !startedThinking {
				startedThinking = true
				progress(map[string]any{
					"status": "正在深度思考…",
					"step": map[string]any{
						"id":    "thinking",
						"kind":  "thinking",
						"title": "深度思考",
						"state": "running",
					},
				})
			}
			progress(map[string]any{
				"thinking":       ev.Thinking,
				"thinking_delta": ev.ThinkingDelta,
				"status":         "正在深度思考…",
			})
		}
		if ev.Text != "" || ev.Delta != "" {
			if startedThinking && !thinkingDone {
				thinkingDone = true
				progress(map[string]any{
					"step": map[string]any{
						"id":    "thinking",
						"kind":  "thinking",
						"title": "完成深度思考",
						"state": "done",
					},
				})
			}
			stream(ev.Text, ev.Delta)
		}
	}
}

func (c *Client) Chat(ctx context.Context, msgs []Message) (string, Usage, error) {
	if c.Key == "" && !c.Keyless {
		return "", Usage{}, errors.New("缺少 API Key")
	}
	resp, err := c.postChat(ctx, map[string]any{"model": c.Model, "messages": msgs, "stream": false}, false)
	if err != nil {
		return "", Usage{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		return "", Usage{}, formatAPIError(resp.StatusCode, raw)
	}
	return parseChatJSON(raw)
}

func (c *Client) ChatStream(ctx context.Context, msgs []Message, onProgress func(text, delta string)) (string, Usage, error) {
	if onProgress == nil {
		return c.Chat(ctx, msgs)
	}
	return c.ChatStreamEvents(ctx, msgs, func(ev StreamEvent) {
		if ev.Text != "" || ev.Delta != "" {
			onProgress(ev.Text, ev.Delta)
		}
	})
}

func (c *Client) ChatStreamEvents(ctx context.Context, msgs []Message, onEvent func(StreamEvent)) (string, Usage, error) {
	if onEvent == nil {
		return c.Chat(ctx, msgs)
	}
	if c.Key == "" && !c.Keyless {
		return "", Usage{}, errors.New("缺少 API Key")
	}
	payload := map[string]any{
		"model":          c.Model,
		"messages":       msgs,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	resp, err := c.postChat(ctx, payload, true)
	if err != nil {
		return "", Usage{}, err
	}
	if resp.StatusCode == 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if strings.Contains(strings.ToLower(string(raw)), "stream_options") {
			delete(payload, "stream_options")
			resp, err = c.postChat(ctx, payload, true)
			if err != nil {
				return "", Usage{}, err
			}
		} else {
			return "", Usage{}, formatAPIError(400, raw)
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		return "", Usage{}, formatAPIError(resp.StatusCode, raw)
	}

	br := bufio.NewReaderSize(resp.Body, 32<<10)
	ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "text/event-stream") && looksLikeJSON(br) {
		raw, _ := io.ReadAll(io.LimitReader(br, 8<<20))
		text, usage, err := parseChatJSON(raw)
		if err != nil {
			return "", usage, err
		}
		if text != "" {
			onEvent(StreamEvent{Text: text, Delta: text})
		}
		return text, usage, nil
	}

	var (
		full      strings.Builder
		thinking  strings.Builder
		usage     Usage
		sawChoice bool
	)
	for {
		line, rerr := br.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(trimmed, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				if data == "[DONE]" {
					break
				}
				if data != "" {
					var chunk struct {
						Choices []struct {
							Delta struct {
								Content          string `json:"content"`
								ReasoningContent string `json:"reasoning_content"`
								Reasoning        string `json:"reasoning"`
							} `json:"delta"`
							Message struct {
								Content          string `json:"content"`
								ReasoningContent string `json:"reasoning_content"`
								Reasoning        string `json:"reasoning"`
							} `json:"message"`
						} `json:"choices"`
						Usage *Usage `json:"usage"`
						Error *struct {
							Message string `json:"message"`
						} `json:"error"`
					}
					if json.Unmarshal([]byte(data), &chunk) == nil {
						if chunk.Error != nil && chunk.Error.Message != "" {
							return full.String(), usage, fmt.Errorf("模型接口错误：%s", chunk.Error.Message)
						}
						if chunk.Usage != nil {
							usage = *chunk.Usage
						}
						if len(chunk.Choices) > 0 {
							sawChoice = true
							ch := chunk.Choices[0]
							thinkDelta := ch.Delta.ReasoningContent
							if thinkDelta == "" {
								thinkDelta = ch.Delta.Reasoning
							}
							if thinkDelta == "" && thinking.Len() == 0 {
								if ch.Message.ReasoningContent != "" {
									thinkDelta = ch.Message.ReasoningContent
								} else if ch.Message.Reasoning != "" {
									thinkDelta = ch.Message.Reasoning
								}
							}
							if thinkDelta != "" {
								thinking.WriteString(thinkDelta)
								onEvent(StreamEvent{Thinking: thinking.String(), ThinkingDelta: thinkDelta})
							}
							delta := ch.Delta.Content
							if delta == "" && full.Len() == 0 && ch.Message.Content != "" {
								delta = ch.Message.Content
							}
							if delta != "" {
								full.WriteString(delta)
								onEvent(StreamEvent{Text: full.String(), Delta: delta})
							}
						}
					}
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return full.String(), usage, rerr
		}
	}
	if !sawChoice && full.Len() == 0 {
		return "", usage, errors.New("模型接口没有返回内容")
	}
	return full.String(), usage, nil
}

func (c *Client) postChat(ctx context.Context, payload map[string]any, stream bool) (*http.Response, error) {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(c.Base, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream, application/json")
	}
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return client.Do(req)
}

func looksLikeJSON(br *bufio.Reader) bool {
	for {
		b, err := br.Peek(1)
		if err != nil || len(b) == 0 {
			return false
		}
		switch b[0] {
		case ' ', '\t', '\r', '\n':
			_, _ = br.ReadByte()
		case '{':
			return true
		default:
			return false
		}
	}
}

func formatAPIError(status int, raw []byte) error {
	var out struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	msg := strings.TrimSpace(string(raw))
	if out.Error != nil && out.Error.Message != "" {
		msg = out.Error.Message
	}
	if status == 401 {
		msg = "API Key 无效"
	}
	if len(msg) > 300 {
		msg = msg[:300]
	}
	return fmt.Errorf("模型接口返回 %d：%s", status, msg)
}

func parseChatJSON(raw []byte) (string, Usage, error) {
	var out struct {
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
	}
	_ = json.Unmarshal(raw, &out)
	if len(out.Choices) == 0 {
		return "", out.Usage, errors.New("模型接口没有返回内容")
	}
	return out.Choices[0].Message.Content, out.Usage, nil
}

type History struct {
	Dir string
	Max int
}

func ID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

func (h History) path(key string) string { return filepath.Join(h.Dir, ID(key)+".json") }

func (h History) Load(key string) []Message {
	var msgs []Message
	if b, err := os.ReadFile(h.path(key)); err == nil {
		_ = json.Unmarshal(b, &msgs)
	}
	return msgs
}

func (h History) Save(key string, msgs []Message) error {
	max := h.Max
	if max <= 0 {
		max = 40
	}
	if len(msgs) > max {
		msgs = msgs[len(msgs)-max:]
		for len(msgs) > 0 && msgs[0].Role != "user" {
			msgs = msgs[1:]
		}
	}
	if err := os.MkdirAll(h.Dir, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(msgs)
	return os.WriteFile(h.path(key), b, 0o600)
}

func (h History) Clear(key string) { _ = os.Remove(h.path(key)) }

func Converse(ctx context.Context, c *Client, h History, key, system, prompt string, fresh bool) (text, sessionID string, usage Usage, err error) {
	return ConverseWithFiles(ctx, c, h, key, system, prompt, nil, fresh)
}

func ConverseWithFiles(ctx context.Context, c *Client, h History, key, system, prompt string, files []string, fresh bool) (text, sessionID string, usage Usage, err error) {
	return ConverseStream(ctx, c, h, key, system, prompt, files, fresh, nil)
}

func ConverseStream(ctx context.Context, c *Client, h History, key, system, prompt string, files []string, fresh bool, onProgress func(text, delta string)) (text, sessionID string, usage Usage, err error) {
	var onEvent func(StreamEvent)
	if onProgress != nil {
		onEvent = func(ev StreamEvent) {
			if ev.Text != "" || ev.Delta != "" {
				onProgress(ev.Text, ev.Delta)
			}
		}
	}
	return ConverseStreamEvents(ctx, c, h, key, system, prompt, files, fresh, onEvent)
}

func ConverseStreamEvents(ctx context.Context, c *Client, h History, key, system, prompt string, files []string, fresh bool, onEvent func(StreamEvent)) (text, sessionID string, usage Usage, err error) {
	userContent, savedPrompt, err := buildUserContent(prompt, files)
	if err != nil {
		return "", "", Usage{}, err
	}
	var past []Message
	if key != "" {
		if fresh {
			h.Clear(key)
		}
		past = h.Load(key)
	}
	msgs := make([]Message, 0, len(past)+2)
	if system != "" {
		msgs = append(msgs, Message{Role: "system", Content: system})
	}
	msgs = append(msgs, past...)
	msgs = append(msgs, Message{Role: "user", Content: userContent})
	text, usage, err = c.ChatStreamEvents(ctx, msgs, onEvent)
	if err != nil {
		return "", "", usage, err
	}
	if key != "" {
		sessionID = ID(key)
		past = append(past, Message{Role: "user", Content: savedPrompt}, Message{Role: "assistant", Content: text})
		if err := h.Save(key, past); err != nil {
			return text, sessionID, usage, err
		}
	}
	return text, sessionID, usage, nil
}

func buildUserContent(prompt string, files []string) (userContent any, savedPrompt string, err error) {
	if len(files) == 0 {
		return prompt, prompt, nil
	}
	textPrompt := prompt
	var imgParts []map[string]any
	var names []string
	for _, fp := range files {
		info, serr := os.Stat(fp)
		if serr != nil || info.IsDir() {
			return nil, "", fmt.Errorf("找不到附件文件：%s", fp)
		}
		if info.Size() > 10<<20 {
			return nil, "", fmt.Errorf("附件 %s 超过 10 MB 限制", filepath.Base(fp))
		}
		raw, rerr := os.ReadFile(fp)
		if rerr != nil {
			return nil, "", fmt.Errorf("读不出附件 %s：%w", fp, rerr)
		}
		name := filepath.Base(fp)
		names = append(names, name)
		ct := mime.TypeByExtension(filepath.Ext(name))
		if ct == "" || ct == "application/octet-stream" {
			ct = http.DetectContentType(raw)
		}
		baseCT, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(ct)), ";")
		switch baseCT {
		case "image/png", "image/jpeg", "image/gif", "image/webp":
			url := "data:" + baseCT + ";base64," + base64.StdEncoding.EncodeToString(raw)
			imgParts = append(imgParts, map[string]any{
				"type":      "image_url",
				"image_url": map[string]string{"url": url},
			})
		default:
			if isTextAttachment(baseCT, filepath.Ext(name)) && utf8.Valid(raw) {
				body := string(raw)
				if len(body) > 64<<10 {
					body = body[:64<<10] + "\n…（文件内容太长，已截断）"
				}
				textPrompt += "\n\n[文件：" + name + "]\n" + body
			} else {
				textPrompt += "\n[附件：" + name + "（" + baseCT + "）]"
			}
		}
	}
	savedPrompt = prompt + "\n[附件：" + strings.Join(names, "、") + "]"
	if len(imgParts) == 0 {
		return textPrompt, savedPrompt, nil
	}
	parts := make([]map[string]any, 0, 1+len(imgParts))
	parts = append(parts, map[string]any{"type": "text", "text": textPrompt})
	parts = append(parts, imgParts...)
	return parts, savedPrompt, nil
}

func isTextAttachment(baseCT, ext string) bool {
	if strings.HasPrefix(baseCT, "text/") || baseCT == "application/json" || baseCT == "application/xml" || baseCT == "application/javascript" {
		return true
	}
	switch strings.ToLower(ext) {
	case ".txt", ".md", ".json", ".csv", ".log", ".yml", ".yaml", ".xml", ".go", ".ts", ".js", ".py", ".sh", ".sql":
		return true
	}
	return false
}

func Pick(ctx context.Context, c *Client, system, prompt string, choices []string) (choice, reply string, usage Usage, err error) {
	if len(choices) < 2 {
		return "", "", Usage{}, errors.New("至少要有两个选项")
	}
	rule := "你在做一次分类判断。只能从下面的选项里选一个，原样输出这个选项本身，不要解释，不要加标点或其他任何文字。\n选项：\n"
	for _, ch := range choices {
		rule += "- " + ch + "\n"
	}
	if system != "" {
		rule = system + "\n\n" + rule
	}
	reply, usage, err = c.Chat(ctx, []Message{{Role: "system", Content: rule}, {Role: "user", Content: prompt}})
	if err != nil {
		return "", "", usage, err
	}
	choice, ok := Match(reply, choices)
	if !ok {
		short := strings.TrimSpace(reply)
		if r := []rune(short); len(r) > 120 {
			short = string(r[:120]) + "…"
		}
		return "", reply, usage, fmt.Errorf("模型的回答不在选项里：%s", short)
	}
	return choice, reply, usage, nil
}

func Match(reply string, choices []string) (string, bool) {
	trim := func(s string) string {
		return strings.ToLower(strings.Trim(strings.TrimSpace(s), " \t\r\n\"'`*.。,，:：!！「」“”‘’()（）[]【】-"))
	}
	got := trim(reply)
	for _, ch := range choices {
		if trim(ch) == got {
			return ch, true
		}
	}
	found, n := "", 0
	for _, ch := range choices {
		if t := trim(ch); t != "" && strings.Contains(got, t) {
			switch {
			case found == "" || strings.Contains(t, trim(found)):
				found, n = ch, 1
			case !strings.Contains(trim(found), t):
				n++
			}
		}
	}
	return found, n == 1
}
