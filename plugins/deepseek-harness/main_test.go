package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dounx/cat/plugins/internal/faketest"
	cat "github.com/dounx/cat/sdk/go"
	"github.com/dounx/cat/sdk/go/cattest"
)

func TestHarnessMode(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "sk-good")
	bin := faketest.Bin(t, "dsh")
	calls := faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{
		"bin": bin,
	}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	member := &cat.Event{Source: "qq", Conversation: &cat.Conversation{ID: "g1"}, Actor: &cat.Actor{ID: "u1"}}
	out, err := h.Invoke("chat", map[string]any{"prompt": "first", "harness_permission": "workspace-write", "system_prompt": "Be brief."}, member)
	if err != nil || out["text"] != "done 1" || out["session_id"] != "session-1" {
		t.Fatalf("first: %v %v", out, err)
	}
	if out, err = h.Invoke("chat", map[string]any{"prompt": "second", "harness_permission": "workspace-write"}, member); err != nil || out["text"] != "done 2" {
		t.Fatalf("second: %v %v", out, err)
	}
	lines := calls()
	firstArgs := strings.Fields(lines[0])
	if len(firstArgs) < 4 || firstArgs[0] != "ARGS:--profile" || firstArgs[1] != "headless" || firstArgs[2] != "--patch" {
		t.Fatalf("first args should pass stored-auth patch: %s", lines[0])
	}
	patchPath := firstArgs[3]
	if got := strings.Join(firstArgs[4:], " "); got != "--json --approval-policy never --permission-mode workspace-write -" {
		t.Errorf("first args tail: %s", got)
	}
	patch, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range storedAuthEntries {
		if !strings.Contains(string(patch), want) {
			t.Errorf("default patch lacks %q:\n%s", want, patch)
		}
	}
	if !strings.HasPrefix(lines[1], "PROMPT:Be brief.~~first") || lines[2] != "KEY:sk-good" {
		t.Errorf("first prompt/key: %q %q", lines[1], lines[2])
	}
	wantSecond := "ARGS:--profile headless --patch " + patchPath + " --json --approval-policy never --permission-mode workspace-write --session-id session-1 -"
	if lines[3] != wantSecond {
		t.Errorf("second args should resume:\ngot:  %s\nwant: %s", lines[3], wantSecond)
	}
	if !strings.HasPrefix(lines[4], "PROMPT:second") {
		t.Errorf("resumed prompt should not repeat the instructions: %q", lines[4])
	}
}

func TestHarnessMissingCredential(t *testing.T) {
	bin := faketest.Bin(t, "dsh")
	faketest.Log(t)
	t.Setenv("DEEPSEEK_API_KEY", "")
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	_, err := h.Invoke("chat", map[string]any{"prompt": "hi"}, nil)
	if err == nil || !strings.Contains(err.Error(), "没有可用的密钥（llm-deepseek: no API key）") {
		t.Fatalf("err = %v", err)
	}
}

const desktopPatch = `# user layer
- id: locale
  config:
    preference: zh
- id: agent-default-model # picked in the app
  config:
    provider: magpie
    model: "auto/deepseek-v4.1-flash"
- id: llm-pi-ai
  config:
    providers:
      magpie:
        apiKeyEnv: MAGPIE_GATEWAY_KEY
        models:
          - id: auto/glm-5.3
            name: "GLM-5.3"
            input: [text]
- id: llm-deepseek
  disabled: !!js 'true'
- id: im-qqbot
  config:
    token: secret
`

func writeProfile(t *testing.T, home, name, patch string) {
	t.Helper()
	dir := filepath.Join(home, "profiles", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cordis.patch.yml"), []byte(patch), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHarnessBorrowsProfileModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	writeProfile(t, home, "desktop", desktopPatch)
	writeProfile(t, home, "headless", "- id: llm-pi-ai\n  config: {}\n")

	got := listProfiles()
	if len(got) != 2 || got[0] != (dshProfile{"desktop", "magpie", "auto/deepseek-v4.1-flash"}) || got[1] != (dshProfile{name: "headless"}) {
		t.Fatalf("profiles: %+v", got)
	}

	t.Setenv("DEEPSEEK_API_KEY", "sk-good")
	bin := faketest.Bin(t, "dsh")
	calls := faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{Config: map[string]any{"bin": bin}})
	if err := h.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Invoke("chat", map[string]any{"prompt": "hi", "harness_profile": "desktop"}, nil); err != nil {
		t.Fatal(err)
	}
	args := strings.Fields(calls()[0])
	if len(args) < 4 || args[0] != "ARGS:--profile" || args[1] != "headless" || args[2] != "--patch" {
		t.Fatalf("args: %v", args)
	}
	patch, err := os.ReadFile(args[3])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range append(append([]string(nil), storedAuthEntries...), "- id: agent-default-model", "provider: magpie", "- id: llm-pi-ai", "apiKeyEnv: MAGPIE_GATEWAY_KEY", "disabled: !!js 'true'") {
		if !strings.Contains(string(patch), want) {
			t.Errorf("patch lacks %q:\n%s", want, patch)
		}
	}
	for _, not := range []string{"im-qqbot", "secret", "locale"} {
		if strings.Contains(string(patch), not) {
			t.Errorf("patch must not carry %q:\n%s", not, patch)
		}
	}

	profileOpts, err := h.Options("chat", "harness_profile")
	if err != nil || len(profileOpts) != 2 || profileOpts[0].Value != "desktop" {
		t.Fatalf("profile options: %+v %v", profileOpts, err)
	}
	opts, err := h.Options("chat", "model")
	if err != nil || len(opts) != 1 || opts[0].Value != "magpie/auto/glm-5.3" || opts[0].Title != "GLM-5.3" {
		t.Fatalf("options: %+v %v", opts, err)
	}

	writeProfile(t, home, "web", "- id: locale\n  config: {}\n")
	if _, err := overlay("web", "", t.TempDir()); err == nil {
		t.Fatal("profile without a model should be an error")
	}

	if _, err := h.Invoke("chat", map[string]any{"prompt": "hi", "model": "magpie/auto/glm-5.3", "new_session": true}, nil); err != nil {
		t.Fatal(err)
	}
	own, _ := os.ReadFile(strings.Fields(calls()[3])[3])
	if !strings.Contains(string(own), `provider: "magpie"`) || !strings.Contains(string(own), `model: "auto/glm-5.3"`) ||
		strings.Contains(string(own), "deepseek-v4.1-flash") || !strings.Contains(string(own), "apiKeyEnv: MAGPIE_GATEWAY_KEY") {
		t.Fatalf("patch for the action's model:\n%s", own)
	}
	for _, want := range storedAuthEntries {
		if !strings.Contains(string(own), want) {
			t.Fatalf("model patch lacks %q:\n%s", want, own)
		}
	}
	if _, err := h.Invoke("chat", map[string]any{"prompt": "hi", "model": "glm"}, nil); err == nil || !strings.Contains(err.Error(), "提供方/模型") {
		t.Fatalf("a model without its provider should be refused: %v", err)
	}
}

func TestSetupTriesTheHarness(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	t.Setenv("DEEPSEEK_API_KEY", "sk-good")
	writeProfile(t, home, "desktop", desktopPatch)
	bin := faketest.Bin(t, "dsh")
	calls := faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{})
	cfg, err := h.RunSetup(map[string]any{"bin": bin})
	if err != nil {
		t.Fatal(err)
	}
	if cfg["bin"] != bin || len(cfg) != 1 {
		t.Fatalf("config should only keep connection fields: %+v", cfg)
	}
	if lines := calls(); len(lines) != 3 || !strings.Contains(lines[0], "--patch") {
		t.Fatalf("setup should have tried the Harness with the desktop model:\n%s", strings.Join(lines, "\n"))
	}
}

func TestSetupProbeFailureCancels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	t.Setenv("DEEPSEEK_API_KEY", "")
	bin := faketest.Bin(t, "dsh")
	faketest.Log(t)
	h := cattest.New(t, New(), cattest.Options{})
	h.Answers <- map[string]any{"confirmed": false}
	_, err := h.RunSetup(map[string]any{"bin": bin})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("err = %v, want cancelled", err)
	}
	sawConfirm := false
	for len(h.Steps) > 0 {
		if s := <-h.Steps; s.Kind == cat.StepConfirm && strings.Contains(s.Title, "DeepSeek Harness 未就绪") {
			sawConfirm = true
		}
	}
	if !sawConfirm {
		t.Fatal("expected confirm step when dsh probe fails")
	}
}

func TestSetupMissingBinary(t *testing.T) {
	h := cattest.New(t, New(), cattest.Options{})
	h.Answers <- map[string]any{"confirmed": false}
	_, err := h.RunSetup(map[string]any{"bin": filepath.Join(t.TempDir(), "missing-dsh")})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("err = %v, want cancelled", err)
	}
	sawConfirm := false
	for len(h.Steps) > 0 {
		if s := <-h.Steps; s.Kind == cat.StepConfirm && strings.Contains(s.Title, "没有找到 DeepSeek Harness") {
			sawConfirm = true
		}
	}
	if !sawConfirm {
		t.Fatal("expected confirm step when dsh is missing")
	}
}

func TestParseDshAccountAuthErrors(t *testing.T) {
	for _, code := range []string{"ACCOUNT_SIGN_IN_REQUIRED", "ACCOUNT_TOKEN_INVALID"} {
		out := []byte(`{"type":"final","sessionId":"s1","reason":{"kind":"error","error":{"message":"Sign in to DeepSeek","code":"` + code + `"}},"text":""}` + "\n")
		_, failure := parseDsh(out)
		if !strings.Contains(failure, "尚未登录 DeepSeek 账号或登录已失效") || !strings.Contains(failure, "Sign in to DeepSeek") {
			t.Errorf("code %s: failure = %q", code, failure)
		}
	}
}
