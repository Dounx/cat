package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	args := os.Args[1:]
	switch name {
	case "claude":
		runClaude(args)
	case "codex":
		runCodex(args)
	case "dsh":
		runDsh(args)
	case "agy":
		runAgy(args)
	default:
		fmt.Fprintf(os.Stderr, "fakecli: unknown persona %q\n", name)
		os.Exit(2)
	}
}

func readStdin() string {
	b, _ := io.ReadAll(os.Stdin)
	return strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
}

func appendLog(lines ...string) int {
	path := os.Getenv("FAKE_LOG")
	if path == "" {
		return 1
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		for _, l := range lines {
			fmt.Fprintln(f, l)
		}
		f.Close()
	}
	b, _ := os.ReadFile(path)
	n := 0
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "ARGS:") {
			n++
		}
	}
	return n
}

func runClaude(args []string) {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("9.9.9 (Claude Code)")
		return
	}
	prompt := readStdin()
	joined := strings.Join(args, " ")
	cwd, _ := os.Getwd()
	n := appendLog(
		"ARGS:"+joined,
		"PROMPT:"+prompt,
		fmt.Sprintf("ENV:%s|%s|%s", os.Getenv("ANTHROPIC_BASE_URL"), os.Getenv("ANTHROPIC_AUTH_TOKEN"), os.Getenv("ANTHROPIC_MODEL")),
		"CWD:"+cwd,
	)
	if strings.Contains(joined, "--resume gone") {
		fmt.Println(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"No conversation found with session ID: gone","session_id":""}`)
		os.Exit(1)
	}
	if strings.Contains(prompt, "explode") {
		fmt.Println(`{"type":"result","subtype":"success","is_error":true,"result":"Failed to authenticate","session_id":"sess-err"}`)
		os.Exit(1)
	}
	fmt.Println("some warning on stdout")
	if strings.Contains(joined, "--output-format stream-json") {
		fmt.Println(`{"type":"system","subtype":"init","model":"claude-sonnet-4-6"}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"thinking"}}}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"let me think"}}}`)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`)
		fmt.Printf(`{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text"}}}` + "\n")
		fmt.Printf(`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"reply %d"}}}`+"\n", n)
		fmt.Println(`{"type":"stream_event","event":{"type":"content_block_stop","index":1}}`)
	}
	fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"result":"reply %d","session_id":"sess-%d","total_cost_usd":0.01,"num_turns":1,"duration_ms":5}`+"\n", n, n)
}

func runCodex(args []string) {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("codex-cli 0.0.0")
		return
	}
	prompt := readStdin()
	joined := strings.Join(args, " ")
	n := appendLog(
		"ARGS:"+joined,
		"PROMPT:"+strings.ReplaceAll(prompt, "\n", "~"),
	)
	outPath := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-o" {
			outPath = args[i+1]
		}
	}
	if strings.Contains(joined, "resume") && strings.Contains(joined, "gone") {
		fmt.Println(`{"type":"error","message":"session not found"}`)
		os.Exit(1)
	}
	if strings.Contains(prompt, "explode") {
		fmt.Println(`{"type":"thread.started","thread_id":"t-x"}`)
		fmt.Println(`{"type":"turn.failed","error":{"message":"quota exceeded"}}`)
		os.Exit(1)
	}
	fmt.Printf(`{"type":"thread.started","thread_id":"thread-%d"}`+"\n", n)
	fmt.Println(`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Codex is ignoring 2 unrecognized configuration settings."}}`)
	fmt.Println(`{"type":"turn.started"}`)
	fmt.Printf(`{"type":"item.completed","item":{"id":"item_1","type":"agent_message","text":"answer %d"}}`+"\n", n)
	fmt.Println(`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":2}}`)
	if outPath != "" {
		_ = os.WriteFile(outPath, []byte(fmt.Sprintf("answer %d", n)), 0o644)
	}
}

func runDsh(args []string) {
	prompt := readStdin()
	joined := strings.Join(args, " ")
	key := os.Getenv("DEEPSEEK_API_KEY")
	n := appendLog(
		"ARGS:"+joined,
		"PROMPT:"+strings.ReplaceAll(prompt, "\n", "~"),
		"KEY:"+key,
	)
	if key == "" {
		fmt.Println(`{"type":"session","sessionId":"session-x","cwd":"/tmp"}`)
		fmt.Println(`{"type":"final","sessionId":"session-x","reason":{"kind":"error","error":{"message":"llm-deepseek: no API key","code":"MISSING_CREDENTIAL"}},"text":""}`)
		return
	}
	fmt.Printf(`{"type":"session","sessionId":"session-%d","cwd":"/tmp"}`+"\n", n)
	fmt.Println(`{"type":"status","phase":"turn_start","turn":1}`)
	fmt.Printf(`{"type":"final","sessionId":"session-%d","reason":{"kind":"completed"},"text":"done %d"}`+"\n", n, n)
}

func runAgy(args []string) {
	if len(args) > 0 && args[0] == "--version" {
		fmt.Println("1.5.16")
		return
	}
	if len(args) > 0 && args[0] == "models" {
		fmt.Fprintln(os.Stderr, "Fetching available models...")
		fmt.Println("gemini-4-neon-high\tGemini 4 Neon (High)")
		fmt.Println("claude-sonnet-5-5-medium\tClaude Sonnet 5.5 (Medium)")
		return
	}
	if len(args) > 0 && args[0] == "agents" {
		fmt.Println("reviewer")
		fmt.Println("firestore-rules-author")
		return
	}
	raw := readStdin()
	prompt := raw
	var msg struct {
		Event   string `json:"event"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(raw), &msg) == nil && msg.Event == "user" {
		prompt = msg.Message.Content
	}
	joined := strings.Join(args, " ")
	cwd, _ := os.Getwd()
	n := appendLog(
		"ARGS:"+joined,
		"PROMPT:"+strings.ReplaceAll(prompt, "\n", "~"),
		"CWD:"+cwd,
	)
	if strings.Contains(joined, "--conversation gone") {
		fmt.Fprintln(os.Stderr, `error: conversation "gone" not found`)
		fmt.Println(`{"event":"result","result":{"conversation_id":"gone","status":"ERROR","response":"","error":"conversation \"gone\" not found","duration_seconds":0.01,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0}}}`)
		os.Exit(1)
	}
	if strings.Contains(prompt, "explode") {
		fmt.Println(`{"event":"result","result":{"conversation_id":"conv-err","status":"ERROR","response":"","error":"authentication required","duration_seconds":0.05,"num_turns":0,"usage":{"input_tokens":0,"output_tokens":0,"thinking_tokens":0,"cache_read_tokens":0,"total_tokens":0}}}`)
		os.Exit(1)
	}
	convID := fmt.Sprintf("conv-%d", n)
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--conversation" {
			convID = args[i+1]
		}
	}
	fmt.Printf(`{"event":"init","conversation_id":"%s","init":{"cwd":%q,"permission_mode":"request-review"}}`+"\n", convID, cwd)
	fmt.Printf(`{"event":"step_update","step_update":{"conversation_id":"%s","step_index":0,"state":"DONE","step_type":"user_input"}}`+"\n", convID)
	fmt.Printf(`{"event":"step_update","step_update":{"conversation_id":"%s","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"answer %d\n"}}`+"\n", convID, n)
	fmt.Printf(`{"event":"result","result":{"conversation_id":"%s","status":"SUCCESS","response":"answer %d\n","duration_seconds":1.25,"num_turns":%d,"usage":{"input_tokens":100,"output_tokens":12,"thinking_tokens":4,"cache_read_tokens":50,"total_tokens":112}}}`+"\n", convID, n, n)
}
