package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dounx/cat/plugins/internal/faketest"
	cat "github.com/dounx/cat/sdk/go"
	"github.com/dounx/cat/sdk/go/cattest"
)

func msg(actor, conv string) *cat.Event {
	return &cat.Event{Source: "tg-1", Type: "message.created", Actor: &cat.Actor{ID: actor}, Conversation: &cat.Conversation{ID: conv}}
}

func TestAntigravityChatSessions(t *testing.T) {
	bin := faketest.Bin(t, "agy")
	calls := faketest.Log(t)
	work := t.TempDir()
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}

	out, err := h.Invoke("chat", map[string]any{
		"prompt":        "--help me please",
		"cwd":           work,
		"model":         "gemini-4-hydrogen-medium",
		"effort":        "medium",
		"agent":         "reviewer",
		"system_prompt": "Answer in Chinese.",
	}, msg("7", "c1"))
	if err != nil || out["text"] != "answer 1" || out["session_id"] != "conv-1" || out["turns"] != float64(1) || out["duration_ms"] != float64(1250) {
		t.Fatalf("first: %v %v", out, err)
	}
	out, err = h.Invoke("chat", map[string]any{"prompt": "second", "cwd": work}, msg("7", "c1"))
	if err != nil || out["text"] != "answer 2" || out["session_id"] != "conv-1" {
		t.Fatalf("second: %v %v", out, err)
	}
	out, err = h.Invoke("chat", map[string]any{"prompt": "reset", "cwd": work, "new_session": true}, msg("7", "c1"))
	if err != nil || out["session_id"] != "conv-3" {
		t.Fatalf("reset: %v %v", out, err)
	}

	var argLines, promptLines, cwdLines []string
	for _, l := range calls() {
		switch {
		case strings.HasPrefix(l, "ARGS:"):
			argLines = append(argLines, l)
		case strings.HasPrefix(l, "PROMPT:"):
			promptLines = append(promptLines, l)
		case strings.HasPrefix(l, "CWD:"):
			cwdLines = append(cwdLines, l)
		}
	}
	if len(argLines) != 3 {
		t.Fatalf("want 3 runs, got %v", argLines)
	}
	first := argLines[0]
	for _, want := range []string{
		"--input-format stream-json --output-format stream-json --disable-slash-commands",
		"--settings " + readOnlySettings,
		"--model gemini-4-hydrogen-medium",
		"--effort medium",
		"--agent reviewer",
	} {
		if !strings.Contains(first, want) {
			t.Errorf("first args missing %q: %s", want, first)
		}
	}
	if strings.Contains(first, "--conversation") || strings.Contains(first, "help me") {
		t.Errorf("first run must not resume or put prompt in args: %s", first)
	}
	if promptLines[0] != "PROMPT:Answer in Chinese.~~--help me please" {
		t.Errorf("first prompt should carry system prompt: %q", promptLines[0])
	}
	if !strings.Contains(argLines[1], "--conversation conv-1") {
		t.Errorf("second run should resume conv-1: %s", argLines[1])
	}
	if promptLines[1] != "PROMPT:second" {
		t.Errorf("resumed prompt should not repeat system prompt: %q", promptLines[1])
	}
	if strings.Contains(argLines[2], "--conversation") {
		t.Errorf("new_session must not resume: %s", argLines[2])
	}
	if !strings.HasSuffix(cwdLines[0], strings.TrimPrefix(work, "/private")) && !strings.Contains(cwdLines[0], work) {
		t.Errorf("cwd: %s want %s", cwdLines[0], work)
	}
	if h.State("session:tg-1:c1") != "conv-3" {
		t.Errorf("stored session: %s", h.State("session:tg-1:c1"))
	}
}

func TestPermissionModes(t *testing.T) {
	cases := []struct {
		mode string
		want []string
	}{
		{mode: "read-only", want: []string{"--settings", readOnlySettings}},
		{mode: "accept-edits", want: []string{"--mode", "accept-edits", "--settings", acceptEditsSettings}},
		{mode: "auto", want: []string{"--mode", "auto", "--sandbox"}},
		{mode: "bypass", want: []string{"--dangerously-skip-permissions"}},
	}
	for _, tc := range cases {
		got := strings.Join(args(options{permissionMode: tc.mode}, ""), " ")
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("mode %q args %q missing %q", tc.mode, got, w)
			}
		}
	}
}

func TestAttachmentsAddDir(t *testing.T) {
	bin := faketest.Bin(t, "agy")
	calls := faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Invoke("chat", map[string]any{
		"prompt": "看下附件",
		"files":  []any{map[string]any{"path": "/tmp/blobs/a.png"}, "/tmp/blobs/b.txt"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	all := calls()
	var argLines []string
	for _, l := range all {
		if strings.HasPrefix(l, "ARGS:") {
			argLines = append(argLines, l)
		}
	}
	if len(argLines) != 1 || !strings.Contains(argLines[0], "--add-dir /tmp/blobs") {
		t.Fatalf("expected --add-dir /tmp/blobs in %v", argLines)
	}
	if strings.Count(argLines[0], "--add-dir /tmp/blobs") != 1 {
		t.Fatalf("expected deduplicated --add-dir in %v", argLines[0])
	}
	joined := strings.Join(all, "\n")
	if !strings.Contains(joined, "/tmp/blobs/a.png") || !strings.Contains(joined, "/tmp/blobs/b.txt") {
		t.Fatalf("expected file paths in prompt log: %q", joined)
	}
}

func TestFailuresAndLostConversation(t *testing.T) {
	bin := faketest.Bin(t, "agy")
	calls := faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{
		Config: map[string]any{"bin": bin},
		State:  map[string]string{"session:k": "gone"},
	})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	out, err := h.Invoke("chat", map[string]any{"prompt": "hi", "session_key": "k"}, nil)
	if err != nil || out["session_id"] != "conv-2" {
		t.Fatalf("lost session fallback: %v %v (%v)", out, err, calls())
	}
	_, err = h.Invoke("chat", map[string]any{"prompt": "explode", "session_key": "k"}, nil)
	if err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("auth error: %v", err)
	}
	if got := h.State("session:k"); got != "conv-2" {
		t.Fatalf("failed turn should not overwrite stored session: got %q", got)
	}
	var argCount int
	for _, l := range calls() {
		if strings.HasPrefix(l, "ARGS:") {
			argCount++
		}
	}
	if argCount != 3 {
		t.Fatalf("auth error should not trigger retry fallback, got %d calls", argCount)
	}
	if _, err := h.Invoke("chat", map[string]any{"prompt": "   "}, nil); err == nil {
		t.Fatal("empty prompt should fail")
	}
}

func TestMissingCLIAndInvalidParams(t *testing.T) {
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": "/nonexistent/agy"}})
	if err := h.Start(); err == nil || !strings.Contains(err.Error(), "安装官方 Antigravity CLI") {
		t.Fatalf("err = %v", err)
	}

	bin := faketest.Bin(t, "agy")
	h2 := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h2.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := h2.Invoke("chat", map[string]any{"prompt": "hi", "permission_mode": "unknown"}, nil); err == nil || !strings.Contains(err.Error(), "未知的权限模式") {
		t.Fatalf("invalid permission_mode err = %v", err)
	}
	if _, err := h2.Invoke("chat", map[string]any{"prompt": "hi", "effort": "ultra"}, nil); err == nil || !strings.Contains(err.Error(), "未知的推理深度") {
		t.Fatalf("invalid effort err = %v", err)
	}
}

func TestSetup(t *testing.T) {
	bin := faketest.Bin(t, "agy")
	h := cattest.New(t, New(), cattest.Options{})
	cfg, err := h.RunSetup(map[string]any{"bin": bin})
	if err != nil {
		t.Fatal(err)
	}
	if cfg["bin"] != bin || len(cfg) != 1 {
		t.Fatalf("config should only keep connection fields: %+v", cfg)
	}
	foundInfo := false
	for len(h.Steps) > 0 {
		if s := <-h.Steps; s.Kind == cat.StepInfo && strings.Contains(s.Title, "Antigravity CLI 1.5.16") {
			foundInfo = true
		}
	}
	if !foundInfo {
		t.Fatal("expected info step reporting detected agy version")
	}

	h2 := cattest.New(t, New(), cattest.Options{})
	h2.Answers <- map[string]any{"confirmed": false}
	if _, err := h2.RunSetup(map[string]any{"bin": "/nonexistent/agy"}); err == nil {
		t.Fatal("declining missing CLI should cancel setup")
	}
	sawConfirm := false
	for len(h2.Steps) > 0 {
		if s := <-h2.Steps; s.Kind == cat.StepConfirm && strings.Contains(s.Title, "没有找到 Antigravity CLI") {
			sawConfirm = true
		}
	}
	if !sawConfirm {
		t.Fatal("expected confirm step when agy is missing")
	}
}

func TestParseRealStream(t *testing.T) {
	stream := `{"event":"init","conversation_id":"d323cc31-d292-426d-bcf6-35f628f8059d","init":{"cwd":"/tmp/work","permission_mode":"request-review"}}
{"event":"step_update","step_update":{"conversation_id":"d323cc31-d292-426d-bcf6-35f628f8059d","step_index":0,"state":"DONE","step_type":"user_input"}}
{"event":"step_update","step_update":{"conversation_id":"d323cc31-d292-426d-bcf6-35f628f8059d","step_index":4,"state":"ACTIVE","step_type":"agent_response","text_delta":"pong"}}
{"event":"result","result":{"conversation_id":"d323cc31-d292-426d-bcf6-35f628f8059d","status":"SUCCESS","response":"pong\n","duration_seconds":6.365812,"num_turns":2,"usage":{"input_tokens":56237,"output_tokens":73,"thinking_tokens":69,"cache_read_tokens":0,"total_tokens":56310}}}`
	res, status, failure, ok := parse([]byte(stream))
	if !ok || status != "SUCCESS" || failure != "" || res.Text != "pong" || res.SessionID != "d323cc31-d292-426d-bcf6-35f628f8059d" || res.Turns != 2 || res.DurationMS != 6365 || res.Usage["output_tokens"] != float64(73) {
		t.Fatalf("parse: res=%+v status=%q failure=%q ok=%v", res, status, failure, ok)
	}
}

func TestAntigravityOptionsAndStreaming(t *testing.T) {
	bin := faketest.Bin(t, "agy")
	faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}

	models, err := h.Options("chat", "model")
	if err != nil {
		t.Fatalf("Options(model): %v", err)
	}
	if len(models) != 2 || models[0].Value != "gemini-4-neon-high" || models[0].Title != "Gemini 4 Neon (High)" {
		t.Fatalf("models = %+v", models)
	}

	agents, err := h.Options("chat", "agent")
	if err != nil {
		t.Fatalf("Options(agent): %v", err)
	}
	if len(agents) != 2 || agents[0].Value != "reviewer" {
		t.Fatalf("agents = %+v", agents)
	}

	var events []map[string]any
	out, err := h.InvokeWithProgress("chat", map[string]any{"prompt": "hello"}, nil, func(data map[string]any) {
		events = append(events, data)
	})
	if err != nil || out["text"] != "answer 1" {
		t.Fatalf("InvokeWithProgress: out=%v err=%v", out, err)
	}
	var sawInit, sawThinking, sawText bool
	for _, ev := range events {
		if step, ok := ev["step"].(map[string]any); ok {
			if step["id"] == "init" {
				sawInit = true
			}
			if step["kind"] == "thinking" {
				sawThinking = true
			}
		}
		if txt, _ := ev["text"].(string); strings.Contains(txt, "answer 1") {
			sawText = true
		}
	}
	if !sawInit || !sawThinking || !sawText {
		t.Fatalf("expected init/thinking/text progress events, got %+v", events)
	}
}

func TestParseModelsFormats(t *testing.T) {
	raw := "Fetching available models...\ngemini-4-neon-high             Gemini 4 Neon (High)\nclaude-opus-5-5-low\tClaude Opus 5.5 (Low)\n"
	opts := parseModels([]byte(raw))
	if len(opts) != 2 || opts[0].Value != "gemini-4-neon-high" || opts[0].Title != "Gemini 4 Neon (High)" || opts[1].Value != "claude-opus-5-5-low" {
		t.Fatalf("parseModels = %+v", opts)
	}
}

func TestRealAntigravity(t *testing.T) {
	if os.Getenv("CAT_REAL_ANTIGRAVITY") == "" {
		t.Skip("set CAT_REAL_ANTIGRAVITY=1 to run against the real Antigravity CLI")
	}
	bin, err := findAgy("")
	if err != nil {
		t.Fatal(err)
	}
	o := options{bin: bin, cwd: t.TempDir(), permissionMode: "read-only"}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	first, err := run(ctx, o, "Remember the word 'mango'. Reply with exactly: ok", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first: %+v", first)
	if first.SessionID == "" {
		t.Fatal("missing conversation_id from first turn")
	}
	second, err := run(ctx, o, "What word did I ask you to remember? Reply with just that word.", first.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("second: %+v", second)
	if !strings.Contains(strings.ToLower(second.Text), "mango") {
		t.Fatalf("the resumed session lost its context: %q", second.Text)
	}
}
