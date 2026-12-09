package engine_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/dounx/cat/core/engine"
	"github.com/dounx/cat/core/event"
	"github.com/dounx/cat/core/plugin"
	"github.com/dounx/cat/core/rules"
	"github.com/dounx/cat/core/store"
)

type fakeAI struct {
	plugin.Base
	mu      sync.Mutex
	replies []string
	prompts []string
	systems []string
	models  []string
	stream  bool
	onCall  func(call int)
	calls   int
}

func (f *fakeAI) Invoke(ctx context.Context, action string, params map[string]any, ictx plugin.InvokeContext) (map[string]any, error) {
	if action != "chat" {
		return nil, plugin.ErrUnknownAction(action)
	}
	f.mu.Lock()
	f.calls++
	call := f.calls
	f.prompts = append(f.prompts, params["prompt"].(string))
	if s, ok := params["system_prompt"].(string); ok {
		f.systems = append(f.systems, s)
	}
	if m, ok := params["model"].(string); ok {
		f.models = append(f.models, m)
	}
	var reply string
	if len(f.replies) > 0 {
		reply = f.replies[0]
		f.replies = f.replies[1:]
	}
	stream := f.stream
	hook := f.onCall
	f.mu.Unlock()
	if hook != nil {
		hook(call)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if stream && ictx.Progress != nil && len(reply) > 4 {
		ictx.Progress(map[string]any{"text": reply[:4], "delta": reply[:4]})
		ictx.Progress(map[string]any{"text": reply, "delta": reply[4:]})
	}
	return map[string]any{"text": reply}, nil
}

func registerFakeAI(t *testing.T, e *engine.Engine, ai *fakeAI) string {
	t.Helper()
	e.RegisterPlugin(plugin.Manifest{
		ID:           "mock-ai",
		Name:         "Mock AI",
		Category:     plugin.CategoryProcessor,
		Capabilities: []string{plugin.CapAction},
		Actions: []plugin.ActionSpec{
			{Name: "chat", Title: "对话"},
			{Name: "judge", Title: "判断"},
		},
	}, func(map[string]any) (plugin.Instance, error) { return ai, nil })
	inst, err := e.SaveInstance(store.Instance{Plugin: "mock-ai", Name: "我的 AI", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, e, inst.ID)
	return inst.ID
}

func TestAssistRuleGenerateAndStream(t *testing.T) {
	e := newEngine(t)
	hook, err := e.SaveInstance(store.Instance{Plugin: "webhook", Name: "部署钩子", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, e, hook.ID)
	waitRunning(t, e, "http")

	if _, err := e.Emit(&event.Event{
		Source:       hook.ID,
		Plugin:       "webhook",
		Type:         "webhook.received",
		Conversation: &event.Conversation{ID: "conv-1", Name: "运维群"},
		Payload:      map[string]any{"text": "deploy prod", "env": "prod"},
	}); err != nil {
		t.Fatal(err)
	}

	ai := &fakeAI{
		stream: true,
		replies: []string{
			"已为你搭建部署转发规则。\n\n```cat-rule\n" +
				`{"name":"部署转发","graph":{"nodes":[{"id":"t1","kind":"trigger","sources":["` + hook.ID + `"],"types":["webhook.received"]},{"id":"c1","kind":"condition","condition":"payload?.env == \"prod\""},{"id":"s1","kind":"action","instance":"http","action":"request","params":{"url":"https://example.com/deploy","body":"{{ payload.text }}"}}],"edges":[{"from":"t1","to":"c1"},{"from":"c1","to":"s1"}]}}` +
				"\n```",
		},
	}
	aiID := registerFakeAI(t, e, ai)

	draft := &rules.Rule{
		ID:      "r-existing",
		Name:    "旧名字",
		Enabled: true,
		Graph: &rules.Graph{
			Nodes: []rules.Node{
				{Step: rules.Step{ID: "t1"}, Kind: rules.KindTrigger, Meta: map[string]any{"x": 10.0, "y": 20.0}},
				{
					Step:      rules.Step{ID: "c1"},
					Kind:      rules.KindCondition,
					Condition: `payload?.env == "staging"`,
					Meta: map[string]any{
						"x":       260.0,
						"y":       20.0,
						"builder": map[string]any{"mode": "builder", "rows": []any{map[string]any{"field": "payload.env"}}},
					},
				},
			},
		},
	}

	var phases []string
	var deltas int
	res, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "只转发 prod 环境"}},
		Rule:     draft,
	}, func(ev engine.AssistEvent) {
		if ev.Phase != "" {
			phases = append(phases, ev.Phase)
		}
		if ev.Delta != "" {
			deltas++
		}
	})
	if err != nil {
		t.Fatalf("AssistRule failed: %v", err)
	}
	if res.Rule == nil {
		t.Fatalf("expected rule, got nil (warnings=%v)", res.Warnings)
	}
	if res.Rule.ID != "r-existing" {
		t.Fatalf("expected ID preserved, got %q", res.Rule.ID)
	}
	if !res.Rule.Enabled {
		t.Fatalf("expected omitted enabled to preserve true")
	}
	if res.Reply != "已为你搭建部署转发规则。" {
		t.Fatalf("unexpected reply: %q", res.Reply)
	}
	if deltas < 2 {
		t.Fatalf("expected streaming deltas, got %d", deltas)
	}
	if len(phases) == 0 || phases[0] != "thinking" {
		t.Fatalf("unexpected phases: %v", phases)
	}
	var c1 *rules.Node
	for i := range res.Rule.Graph.Nodes {
		if res.Rule.Graph.Nodes[i].ID == "c1" {
			c1 = &res.Rule.Graph.Nodes[i]
		}
	}
	if c1 == nil || c1.Meta["x"] != 260.0 {
		t.Fatalf("expected c1 x preserved, got %+v", c1)
	}
	if _, hasBuilder := c1.Meta["builder"]; hasBuilder {
		t.Fatalf("expected stale builder dropped when condition changed")
	}
	if len(ai.systems) != 1 || !strings.Contains(ai.systems[0], "运维群") || !strings.Contains(ai.systems[0], "deploy prod") {
		t.Fatalf("expected recent event and conversation in system context")
	}
}

func TestAssistRuleAutoRepair(t *testing.T) {
	e := newEngine(t)
	waitRunning(t, e, "http")

	ai := &fakeAI{
		replies: []string{
			"先试试这个。\n\n```cat-rule\n" +
				`{"name":"错误规则","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger"},{"id":"s1","kind":"action","instance":"ghost-instance","action":"send","params":{"text":"{{ payload.text"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
			"已修正接入和模板。\n\n```cat-rule\n" +
				`{"name":"正确规则","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger"},{"id":"s1","kind":"action","instance":"http","action":"request","params":{"url":"https://example.com","body":"{{ payload.text }}"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
		},
	}
	aiID := registerFakeAI(t, e, ai)

	var sawRepair bool
	res, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "发 HTTP 请求"}},
	}, func(ev engine.AssistEvent) {
		if ev.Phase == "repairing" {
			sawRepair = true
		}
	})
	if err != nil {
		t.Fatalf("AssistRule failed: %v", err)
	}
	if !sawRepair || !res.Repaired {
		t.Fatalf("expected auto repair, sawRepair=%v repaired=%v", sawRepair, res.Repaired)
	}
	if res.Rule == nil || res.Rule.Name != "正确规则" {
		t.Fatalf("unexpected repaired rule: %+v", res.Rule)
	}
	if len(ai.prompts) != 2 || !strings.Contains(ai.prompts[1], "ghost-instance") {
		t.Fatalf("expected repair prompt to mention validation error")
	}
}

func TestAssistRuleRepairFailureReturnsWarning(t *testing.T) {
	e := newEngine(t)
	ai := &fakeAI{
		replies: []string{
			"试试看。\n\n```cat-rule\n{\"name\":\"bad\",\"graph\":{\"nodes\":[{\"id\":\"s1\",\"kind\":\"action\",\"instance\":\"nope\",\"action\":\"run\"}],\"edges\":[]}}\n```",
			"还是不对。\n\n```cat-rule\n{\"name\":\"bad\",\"graph\":{\"nodes\":[{\"id\":\"s1\",\"kind\":\"action\",\"instance\":\"nope\",\"action\":\"run\"}],\"edges\":[]}}\n```",
		},
	}
	aiID := registerFakeAI(t, e, ai)

	res, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "帮我写一条规则"}},
	}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Rule != nil {
		t.Fatalf("expected nil rule when repair fails, got %+v", res.Rule)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "校验") {
		t.Fatalf("expected validation warning, got %v", res.Warnings)
	}
}

func TestAssistRulePlainQuestionAndStoppedWarning(t *testing.T) {
	e := newEngine(t)
	stopped, err := e.SaveInstance(store.Instance{Plugin: "webhook", Name: "停用的钩子", Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, e, "http")

	ai := &fakeAI{
		replies: []string{
			"你目前还没有接入飞书，建议先在「接入」页添加飞书机器人。",
			"已连接停用的钩子。\n\n```cat-rule\n" +
				`{"name":"测试","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger","sources":["` + stopped.ID + `"]},{"id":"s1","kind":"action","instance":"http","action":"request","params":{"url":"https://example.com"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
		},
	}
	aiID := registerFakeAI(t, e, ai)

	res1, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "发到飞书群"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res1.Rule != nil || !strings.Contains(res1.Reply, "飞书") {
		t.Fatalf("unexpected plain reply: %+v", res1)
	}

	res2, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "用停用的钩子"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Rule == nil || len(res2.Warnings) == 0 || !strings.Contains(res2.Warnings[0], "已停用") {
		t.Fatalf("expected stopped instance warning, got %+v", res2)
	}
}

func TestAssistRuleInputErrors(t *testing.T) {
	e := newEngine(t)
	waitRunning(t, e, "http")

	if _, err := e.AssistRule(context.Background(), engine.AssistRequest{}, nil); err == nil {
		t.Fatal("expected error for empty instance")
	}
	if _, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: "http",
		Messages: []engine.AssistMessage{{Role: "user", Content: "hi"}},
	}, nil); err == nil {
		t.Fatal("expected error for non-chat instance")
	}
}

func TestAssistRuleEmbeddedBackticksAndMockTrial(t *testing.T) {
	e := newEngine(t)
	waitRunning(t, e, "http")

	ai := &fakeAI{
		replies: []string{
			"已生成带 Markdown 提示词的规则。\n\n```cat-rule\n" +
				`{"name":"格式化","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger"},{"id":"s1","kind":"action","instance":"http","action":"request","params":{"url":"https://example.com","body":"请用 ` + "```json" + ` 格式输出：{{ payload.text }}"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
		},
	}
	aiID := registerFakeAI(t, e, ai)

	res, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "为什么刚才没触发"}},
		Trial: &engine.AssistTrial{
			Event: &event.Event{
				Source:  "custom-src",
				Type:    "message.created",
				Payload: map[string]any{"text": "mock-unmatched-payload"},
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("AssistRule failed: %v", err)
	}
	if res.Rule == nil {
		t.Fatalf("expected valid rule despite embedded backticks, warnings=%v", res.Warnings)
	}
	body, _ := res.Rule.Graph.Nodes[1].Params["body"].(string)
	if !strings.Contains(body, "```json") {
		t.Fatalf("expected embedded backticks preserved, got %q", body)
	}
	if len(ai.systems) != 1 || !strings.Contains(ai.systems[0], `"matched":false`) || !strings.Contains(ai.systems[0], "mock-unmatched-payload") {
		t.Fatalf("expected unmatched trial and mock event in context: %s", ai.systems[0])
	}
	if !strings.Contains(ai.systems[0], `"capabilities"`) {
		t.Fatalf("expected capabilities in connection context")
	}
}

func TestAssistRuleValidatesSourceCapabilityAndDollarSource(t *testing.T) {
	e := newEngine(t)
	hook, err := e.SaveInstance(store.Instance{Plugin: "webhook", Name: "钩子", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, e, hook.ID)
	waitRunning(t, e, "http")

	ai := &fakeAI{
		replies: []string{
			"第一版\n\n```cat-rule\n" +
				`{"name":"错误来源","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger","sources":["http"]},{"id":"s1","kind":"action","instance":"http","action":"request","params":{"url":"https://example.com"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
			"修正来源\n\n```cat-rule\n" +
				`{"name":"正确来源","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger","sources":["` + hook.ID + `"]},{"id":"s1","kind":"action","instance":"http","action":"request","params":{"url":"https://example.com"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
			"错误原路动作\n\n```cat-rule\n" +
				`{"name":"错误动作","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger","sources":["` + hook.ID + `"]},{"id":"s1","kind":"action","instance":"$source","action":"nonexistent_action"}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
			"修正原路动作\n\n```cat-rule\n" +
				`{"name":"正确动作","enabled":true,"graph":{"nodes":[{"id":"t1","kind":"trigger","sources":["` + hook.ID + `"]},{"id":"s1","kind":"action","instance":"$source","action":"respond","params":{"body":"ok"}}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
		},
	}
	aiID := registerFakeAI(t, e, ai)

	res1, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "建规则1"}},
	}, nil)
	if err != nil || !res1.Repaired || res1.Rule == nil || res1.Rule.Name != "正确来源" {
		t.Fatalf("expected non-source trigger rejected and repaired, got err=%v res=%+v", err, res1)
	}

	res2, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "建规则2"}},
	}, nil)
	if err != nil || !res2.Repaired || res2.Rule == nil || res2.Rule.Name != "正确动作" {
		t.Fatalf("expected invalid $source action rejected and repaired, got err=%v res=%+v", err, res2)
	}
}

func TestAssistRuleCancelDuringRepair(t *testing.T) {
	e := newEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	ai := &fakeAI{
		replies: []string{
			"坏规则\n\n```cat-rule\n" +
				`{"name":"bad","graph":{"nodes":[{"id":"t1","kind":"trigger"},{"id":"s1","kind":"action","instance":"missing","action":"run"}],"edges":[{"from":"t1","to":"s1"}]}}` +
				"\n```",
			"不会用到",
		},
		onCall: func(call int) {
			if call == 2 {
				cancel()
			}
		},
	}
	aiID := registerFakeAI(t, e, ai)

	_, err := e.AssistRule(ctx, engine.AssistRequest{
		Instance: aiID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "取消测试"}},
	}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestAssistRuleModelSelection(t *testing.T) {
	e := newEngine(t)
	ai := &fakeAI{replies: []string{"好的，我已经看明白需求。"}}
	e.RegisterPlugin(plugin.Manifest{
		ID:           "mock-model-ai",
		Name:         "Mock Model AI",
		Category:     plugin.CategoryProcessor,
		Capabilities: []string{plugin.CapAction},
		Actions: []plugin.ActionSpec{
			{
				Name:  "chat",
				Title: "对话",
				Params: map[string]any{
					"type":     "object",
					"required": []any{"prompt", "model"},
					"properties": map[string]any{
						"prompt": map[string]any{"type": "string"},
						"model":  map[string]any{"type": "string"},
					},
				},
			},
		},
	}, func(map[string]any) (plugin.Instance, error) { return ai, nil })
	inst, err := e.SaveInstance(store.Instance{Plugin: "mock-model-ai", Name: "模型 AI", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, e, inst.ID)

	if _, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: inst.ID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "帮我建规则"}},
	}, nil); err == nil || !strings.Contains(err.Error(), "模型") {
		t.Fatalf("expected missing model error, got %v", err)
	}

	res, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: inst.ID,
		Model:    "gpt-5-mini",
		Messages: []engine.AssistMessage{{Role: "user", Content: "帮我建规则"}},
	}, nil)
	if err != nil || res.Reply == "" {
		t.Fatalf("AssistRule with model failed: %+v %v", res, err)
	}
	if len(ai.models) != 1 || ai.models[0] != "gpt-5-mini" {
		t.Fatalf("expected model passed to chat action, got %v", ai.models)
	}
	if len(ai.systems) != 1 || !strings.Contains(ai.systems[0], `"selected_model":"gpt-5-mini"`) {
		t.Fatalf("expected selected_model in assist context, got %s", ai.systems[0])
	}
}

func TestAssistRuleForwardsThinkingAndSteps(t *testing.T) {
	e := newEngine(t)
	ai := &fakeProgressAI{reply: "已完成分析。"}
	e.RegisterPlugin(plugin.Manifest{
		ID:           "mock-progress-ai",
		Name:         "Mock Progress AI",
		Category:     plugin.CategoryProcessor,
		Capabilities: []string{plugin.CapAction},
		Actions:      []plugin.ActionSpec{{Name: "chat", Title: "对话"}},
	}, func(map[string]any) (plugin.Instance, error) { return ai, nil })
	inst, err := e.SaveInstance(store.Instance{Plugin: "mock-progress-ai", Name: "进度 AI", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	waitRunning(t, e, inst.ID)

	var events []engine.AssistEvent
	res, err := e.AssistRule(context.Background(), engine.AssistRequest{
		Instance: inst.ID,
		Messages: []engine.AssistMessage{{Role: "user", Content: "你好"}},
	}, func(ev engine.AssistEvent) {
		events = append(events, ev)
	})
	if err != nil || res.Reply != "已完成分析。" {
		t.Fatalf("AssistRule: res=%+v err=%v", res, err)
	}
	var sawThinking, sawTool, sawStatus bool
	for _, ev := range events {
		if ev.ThinkingDelta == "正在推理" {
			sawThinking = true
		}
		if ev.Step != nil && ev.Step.Kind == "tool" && ev.Step.Title == "调用工具 search" {
			sawTool = true
		}
		if ev.Message == "正在调用工具 search…" {
			sawStatus = true
		}
	}
	if !sawThinking || !sawTool || !sawStatus {
		t.Fatalf("expected thinking/tool/status events, got %+v", events)
	}
}

type fakeProgressAI struct {
	plugin.Base
	reply string
}

func (f *fakeProgressAI) Invoke(_ context.Context, action string, _ map[string]any, ictx plugin.InvokeContext) (map[string]any, error) {
	if action != "chat" {
		return nil, plugin.ErrUnknownAction(action)
	}
	if ictx.Progress != nil {
		ictx.Progress(map[string]any{
			"status":         "正在深度思考…",
			"thinking":       "正在推理",
			"thinking_delta": "正在推理",
		})
		ictx.Progress(map[string]any{
			"status": "正在调用工具 search…",
			"step": map[string]any{
				"id":    "tool-1",
				"kind":  "tool",
				"title": "调用工具 search",
				"state": "running",
			},
		})
		ictx.Progress(map[string]any{"text": f.reply, "delta": f.reply})
	}
	return map[string]any{"text": f.reply}, nil
}
