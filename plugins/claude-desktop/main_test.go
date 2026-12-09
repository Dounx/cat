package main

import (
	"strings"
	"testing"

	"github.com/dounx/cat/plugins/internal/faketest"
	cat "github.com/dounx/cat/sdk/go"
	"github.com/dounx/cat/sdk/go/cattest"
)

func msg(actor, conv string) *cat.Event {
	return &cat.Event{Source: "tg-1", Type: "message.created", Actor: &cat.Actor{ID: actor, Name: "n"}, Conversation: &cat.Conversation{ID: conv}}
}

func TestChatSessions(t *testing.T) {
	bin := faketest.Bin(t, "claude")
	calls := faketest.Log(t)
	work := t.TempDir()
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}

	out, err := h.Invoke("chat", map[string]any{
		"prompt":          "--help me please",
		"cwd":             work,
		"system_prompt":   "be brief",
		"allowed_tools":   "Read,Bash(git status)",
		"permission_mode": "dontAsk",
		"model":           "claude-sonnet-4-6",
	}, msg("42", "c1"))
	if err != nil || out["text"] != "reply 1" || out["session_id"] != "sess-1" || out["cost_usd"] != 0.01 {
		t.Fatalf("first: %v %v", out, err)
	}
	if out, _ := h.Invoke("chat", map[string]any{"prompt": "again", "cwd": work}, msg("43", "c1")); out["session_id"] != "sess-2" {
		t.Fatalf("second: %v", out)
	}
	if _, err := h.Invoke("chat", map[string]any{"prompt": "other", "cwd": work}, msg("42", "c2")); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Invoke("chat", map[string]any{"prompt": "reset", "cwd": work, "new_session": true}, msg("42", "c1")); err != nil {
		t.Fatal(err)
	}
	var args, prompts, cwds []string
	for _, l := range calls() {
		switch {
		case strings.HasPrefix(l, "ARGS:"):
			args = append(args, l)
		case strings.HasPrefix(l, "PROMPT:"):
			prompts = append(prompts, l)
		case strings.HasPrefix(l, "CWD:"):
			cwds = append(cwds, l)
		}
	}
	if len(args) != 4 {
		t.Fatalf("want 4 runs, got %v", args)
	}
	first := args[0]
	for _, want := range []string{"-p --output-format json", "--allowedTools Read,Bash(git status)", "--permission-mode dontAsk", "--model claude-sonnet-4-6", "--append-system-prompt be brief"} {
		if !strings.Contains(first, want) {
			t.Errorf("args missing %q: %s", want, first)
		}
	}
	if strings.Contains(first, "--resume") || strings.Contains(first, "help me") {
		t.Errorf("first run must not resume, and the prompt must not be an argument: %s", first)
	}
	if prompts[0] != "PROMPT:--help me please" {
		t.Errorf("prompt should arrive on stdin: %s", prompts[0])
	}
	if !strings.Contains(args[1], "--resume sess-1") {
		t.Errorf("second run should resume sess-1: %s", args[1])
	}
	if strings.Contains(args[2], "--resume") || strings.Contains(args[3], "--resume") {
		t.Errorf("new conversation / new_session must not resume: %s | %s", args[2], args[3])
	}
	if !strings.HasSuffix(cwds[0], strings.TrimPrefix(work, "/private")) && !strings.Contains(cwds[0], work) {
		t.Errorf("cwd: %s want %s", cwds[0], work)
	}
	if h.State("session:tg-1:c1") != "sess-4" || h.State("session:tg-1:c2") != "sess-3" {
		t.Errorf("stored sessions: c1=%s c2=%s", h.State("session:tg-1:c1"), h.State("session:tg-1:c2"))
	}
}

func TestErrorsAndLostSession(t *testing.T) {
	bin := faketest.Bin(t, "claude")
	calls := faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{
		Config: map[string]any{"bin": bin},
		State:  map[string]string{"session:k": "gone"},
	})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	out, err := h.Invoke("chat", map[string]any{"prompt": "hi", "session_key": "k"}, nil)
	if err != nil || out["text"] != "reply 2" {
		t.Fatalf("lost session: %v %v (%v)", out, err, calls())
	}
	_, err = h.Invoke("chat", map[string]any{"prompt": "explode"}, nil)
	if err == nil || !strings.Contains(err.Error(), "Failed to authenticate") {
		t.Fatalf("error result: %v", err)
	}
	if _, err := h.Invoke("chat", map[string]any{"prompt": "  "}, nil); err == nil {
		t.Fatal("empty prompt should fail")
	}
}

func TestMissingCLI(t *testing.T) {
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": "/nonexistent/claude"}})
	if err := h.Start(); err == nil || !strings.Contains(err.Error(), "安装 Claude Desktop") {
		t.Fatalf("err = %v", err)
	}
}

func TestSetup(t *testing.T) {
	bin := faketest.Bin(t, "claude")
	h := cattest.New(t, New(), cattest.Options{})
	cfg, err := h.RunSetup(map[string]any{"bin": bin})
	if err != nil {
		t.Fatal(err)
	}
	if cfg["bin"] != bin || len(cfg) != 1 {
		t.Fatalf("config should only keep connection fields: %+v", cfg)
	}

	h2 := cattest.New(t, New(), cattest.Options{})
	h2.Answers <- map[string]any{"confirmed": false}
	if _, err := h2.RunSetup(map[string]any{"bin": "/nonexistent/claude"}); err == nil {
		t.Fatal("declining missing CLI should cancel setup")
	}
}

func TestAttachmentsAddDir(t *testing.T) {
	bin := faketest.Bin(t, "claude")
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
	var args []string
	for _, l := range all {
		if strings.HasPrefix(l, "ARGS:") {
			args = append(args, l)
		}
	}
	if len(args) != 1 || !strings.Contains(args[0], "--add-dir /tmp/blobs") {
		t.Fatalf("expected --add-dir /tmp/blobs in %v", args)
	}
	joined := strings.Join(all, "\n")
	if !strings.Contains(joined, "/tmp/blobs/a.png") || !strings.Contains(joined, "/tmp/blobs/b.txt") {
		t.Fatalf("expected file paths in prompt log: %q", joined)
	}
}

func TestOptionsAndStreaming(t *testing.T) {
	bin := faketest.Bin(t, "claude")
	faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	opts, err := h.Options("chat", "model")
	if err != nil {
		t.Fatalf("Options(model): %v", err)
	}
	if len(opts) < 3 || opts[0].Value != "sonnet" {
		t.Fatalf("opts = %+v", opts)
	}

	var events []map[string]any
	out, err := h.InvokeWithProgress("chat", map[string]any{"prompt": "hi"}, nil, func(data map[string]any) {
		events = append(events, data)
	})
	if err != nil || out["text"] != "reply 1" {
		t.Fatalf("InvokeWithProgress: out=%v err=%v", out, err)
	}
	var sawThinking, sawText bool
	for _, ev := range events {
		if th, _ := ev["thinking"].(string); strings.Contains(th, "let me think") {
			sawThinking = true
		}
		if txt, _ := ev["text"].(string); txt == "reply 1" {
			sawText = true
		}
	}
	if !sawThinking || !sawText {
		t.Fatalf("expected thinking and text events, got %+v", events)
	}
}
