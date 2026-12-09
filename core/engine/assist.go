package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/expr-lang/expr"

	"github.com/dounx/cat/core/event"
	"github.com/dounx/cat/core/plugin"
	"github.com/dounx/cat/core/rules"
	"github.com/dounx/cat/core/store"
)

type AssistMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type AssistTrial struct {
	EventID string       `json:"event_id,omitempty"`
	Event   *event.Event `json:"event,omitempty"`
	Error   string       `json:"error,omitempty"`
	Run     *store.Run   `json:"run,omitempty"`
}

type AssistRequest struct {
	Instance string          `json:"instance"`
	Model    string          `json:"model,omitempty"`
	Messages []AssistMessage `json:"messages"`
	Rule     *rules.Rule     `json:"rule,omitempty"`
	Trial    *AssistTrial    `json:"trial,omitempty"`
}

type AssistStep struct {
	ID     string `json:"id,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Title  string `json:"title,omitempty"`
	Detail string `json:"detail,omitempty"`
	State  string `json:"state,omitempty"`
}

type AssistEvent struct {
	Phase         string      `json:"phase,omitempty"`
	Message       string      `json:"message,omitempty"`
	Text          string      `json:"text,omitempty"`
	Delta         string      `json:"delta,omitempty"`
	Thinking      string      `json:"thinking,omitempty"`
	ThinkingDelta string      `json:"thinking_delta,omitempty"`
	Step          *AssistStep `json:"step,omitempty"`
}

type AssistResult struct {
	Reply    string      `json:"reply"`
	Rule     *rules.Rule `json:"rule,omitempty"`
	Warnings []string    `json:"warnings,omitempty"`
	Repaired bool        `json:"repaired,omitempty"`
}

const assistSystemPrompt = `你是 Cat 事件中心的规则编排助手。你的任务是帮助用户理解、起草、修改和排查 Cat 自动化规则草稿。

规则数据格式（JSON）：
- 顶层字段：name（字符串，简洁中文名）、enabled（布尔值）、graph（{ "nodes": [...], "edges": [...] }）。
- 节点（nodes）都有 id（如 t1、c1、s1，不能重复、不能是 "trigger"）和 kind：
  1. kind = "trigger"：
     - sources：接入 id 数组；留空 [] 表示监听所有非 Cat 自身接入；监听规则失败事件时填 ["cat"] 且 types 填 ["run.failed"]。
     - types：事件类型数组（支持 * 通配）；留空 [] 表示该来源的任意事件。
     - params：可选对象，仅当来源插件有 trigger_params 时填写（如 RSS 订阅源、网页地址、定时时间等）；只要填了 params，sources 必须明确指定来源，不能为空。
  2. kind = "condition"：
     - 表达式模式：填 condition（expr 表达式，可用 payload、actor、conversation、type、source、steps.<id>、loop；可能缺失的字段用可选链如 payload?.mentioned == true）。不带 choices 时表达式必须返回布尔值；带 choices（字符串数组）时表达式返回其中一个选项字符串。
     - 模型判断模式：填 instance（拥有 judge 动作的接入 id）、action = "judge"、params = { "prompt": "..." }（若该动作的 params 声明了其他必填字段如 model，一并填入），可选 choices（字符串数组，不填表示 yes/no）。
     - 出口连线（edges.branch）：无 choices 时，成立走不带 branch（或 ""）的线，不成立走 branch = "else"；有 choices 时，每个选项走 branch = 该选项名，兜底走 branch = "else"。
  3. kind = "action"：
     - instance：目标接入的 id，或 "$source"（表示事件来源的那个接入，用于原路回复等）。
     - action：该接入声明的动作名。
     - params：动作参数对象（AI 的模型、工作目录、权限模式、系统提示等运行时参数均在此设置），字符串值里可用 {{ payload.text }}、{{ conversation.id }}、{{ steps.<节点id>.text }} 等模板引用事件与上游节点输出。
     - 可选字段：retries（整数）、retry_wait_seconds（整数）、continue_on_error（布尔）、timeout_seconds（整数）、stream_reply（布尔）。
- 连线（edges）：{ "from": "起点id", "to": "终点id", "branch": "可选分支名" }。不能指向 trigger 节点；如果形成循环，环路上必须经过至少一个 condition 节点（可用 loop 限制次数）。

严格约束：
1. 只能使用上下文「已有接入」中真实存在的 instance id、action 名与参数名，绝对不要编造不存在的接入 id 或动作名。
2. 如果用户需要的平台还没有接入，先在回复中说明缺少什么接入（参考「未接入的已安装插件」），不要伪造接入 id；只有在现有接入足以完成目标时才生成规则。
3. 如果需要创建或修改规则：先用简洁清晰的中文说明改动思路，然后在回复末尾输出唯一一个代码块，语言标记必须是 cat-rule，内容是完整的规则 JSON：
` + "```cat-rule\n{\"name\":\"...\",\"enabled\":true,\"graph\":{\"nodes\":[...],\"edges\":[...]}}\n```" + `
4. 如果用户只是提问、排查问题但暂不需要改动规则，或需求信息不足需要先确认，直接用中文回答，不要输出 cat-rule 代码块。
5. 修改现有规则时，尽量保留未改动节点的 id，让画布布局保持稳定；需要新增或重组节点时保证所有连线完整、无悬空节点。`

func (e *Engine) AssistRule(ctx context.Context, req AssistRequest, onProgress func(AssistEvent)) (AssistResult, error) {
	instID := strings.TrimSpace(req.Instance)
	if instID == "" {
		return AssistResult{}, errors.New("请先选择一个 AI 接入")
	}
	inst, ok := e.Instance(instID)
	if !ok {
		return AssistResult{}, fmt.Errorf("找不到 AI 接入：%s", instID)
	}
	m, ok := e.Plugin(inst.Plugin)
	if !ok || !pluginHasAction(m, "chat") {
		return AssistResult{}, fmt.Errorf("接入「%s」不支持对话能力", inst.Name)
	}
	model := strings.TrimSpace(req.Model)
	if model == "" && actionRequiresField(m, "chat", "model") {
		if cfgModel, _ := inst.Config["model"].(string); strings.TrimSpace(cfgModel) == "" {
			return AssistResult{}, errors.New("请先选择或填写模型")
		}
	}
	msgs := normalizeAssistMessages(req.Messages)
	if len(msgs) == 0 {
		return AssistResult{}, errors.New("请先输入你的需求")
	}

	emit := func(ev AssistEvent) {
		if onProgress != nil {
			onProgress(ev)
		}
	}

	sysPrompt := assistSystemPrompt + "\n\n" + e.buildAssistContext(req)
	userPrompt := formatAssistConversation(msgs)

	emit(AssistEvent{
		Phase:   "thinking",
		Message: "正在思考并生成规则…",
		Step: &AssistStep{
			ID:    "assist:context",
			Kind:  "status",
			Title: "整理画布与接入上下文",
			State: "done",
		},
	})

	raw, err := e.invokeAssistChat(ctx, instID, model, sysPrompt, userPrompt, func(ev AssistEvent) {
		ev.Phase = "thinking"
		emit(ev)
	})
	if err != nil {
		return AssistResult{}, err
	}

	reply, candidate, hasEnabled, hasBlock, parseErr := parseAssistOutput(raw)
	if !hasBlock && candidate == nil {
		if reply == "" {
			reply = strings.TrimSpace(raw)
		}
		return AssistResult{Reply: reply}, nil
	}

	emit(AssistEvent{
		Phase:   "validating",
		Message: "正在校验规则草稿…",
		Step: &AssistStep{
			ID:    "assist:validate",
			Kind:  "status",
			Title: "校验规则草稿",
			State: "running",
		},
	})
	var valErr error
	if parseErr != nil {
		valErr = parseErr
	} else {
		normalizeAssistRule(candidate, req.Rule, hasEnabled)
		valErr = e.validateAssistRule(candidate)
	}
	if valErr == nil {
		emit(AssistEvent{
			Phase: "validating",
			Step: &AssistStep{
				ID:    "assist:validate",
				Kind:  "status",
				Title: "规则校验通过",
				State: "done",
			},
		})
	} else {
		emit(AssistEvent{
			Phase: "validating",
			Step: &AssistStep{
				ID:     "assist:validate",
				Kind:   "status",
				Title:  "规则校验未通过",
				Detail: trimRunes(valErr.Error(), 120),
				State:  "error",
			},
		})
	}

	repaired := false
	if valErr != nil {
		if ctx.Err() != nil {
			return AssistResult{}, ctx.Err()
		}
		emit(AssistEvent{
			Phase:   "repairing",
			Message: "检测到规则问题，正在自动修正…",
			Step: &AssistStep{
				ID:    "assist:repair",
				Kind:  "status",
				Title: "自动修正规则草稿",
				State: "running",
			},
		})
		repairPrompt := buildAssistRepairPrompt(userPrompt, raw, valErr)
		fixedRaw, rerr := e.invokeAssistChat(ctx, instID, model, sysPrompt, repairPrompt, func(ev AssistEvent) {
			ev.Phase = "repairing"
			ev.Text = ""
			ev.Delta = ""
			if ev.Step != nil && ev.Step.ID != "" {
				s := *ev.Step
				s.ID = "repair:" + s.ID
				ev.Step = &s
			}
			if ev.Message != "" || ev.Thinking != "" || ev.ThinkingDelta != "" || ev.Step != nil {
				emit(ev)
			}
		})
		if ctx.Err() != nil {
			return AssistResult{}, ctx.Err()
		}
		if rerr == nil {
			fixedReply, fixedCand, fixedEnabled, _, fixedParseErr := parseAssistOutput(fixedRaw)
			if fixedParseErr == nil && fixedCand != nil {
				normalizeAssistRule(fixedCand, req.Rule, fixedEnabled)
				if err := e.validateAssistRule(fixedCand); err == nil {
					candidate = fixedCand
					valErr = nil
					repaired = true
					if reply == "" && fixedReply != "" {
						reply = fixedReply
					}
					emit(AssistEvent{
						Phase: "repairing",
						Step: &AssistStep{
							ID:    "assist:repair",
							Kind:  "status",
							Title: "已自动修正规则草稿",
							State: "done",
						},
					})
				} else {
					valErr = err
				}
			} else if fixedParseErr != nil {
				valErr = fixedParseErr
			}
		}
		if valErr != nil {
			emit(AssistEvent{
				Phase: "repairing",
				Step: &AssistStep{
					ID:     "assist:repair",
					Kind:   "status",
					Title:  "自动修正未通过",
					Detail: trimRunes(valErr.Error(), 120),
					State:  "error",
				},
			})
		}
	}

	if valErr != nil {
		if reply == "" {
			reply = "已尝试生成规则，但校验未通过，请补充或调整描述后重试。"
		}
		return AssistResult{
			Reply:    reply,
			Warnings: []string{"生成的规则未通过校验：" + valErr.Error()},
		}, nil
	}

	keepAssistLayout(candidate, req.Rule)
	if reply == "" {
		reply = "已为你准备好规则草稿，请查看画布并演练确认。"
	}
	return AssistResult{
		Reply:    reply,
		Rule:     candidate,
		Warnings: e.assistWarnings(candidate),
		Repaired: repaired,
	}, nil
}

func parseAssistStep(v any) *AssistStep {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	id, _ := m["id"].(string)
	kind, _ := m["kind"].(string)
	title, _ := m["title"].(string)
	detail, _ := m["detail"].(string)
	state, _ := m["state"].(string)
	if strings.TrimSpace(title) == "" && strings.TrimSpace(id) == "" {
		return nil
	}
	return &AssistStep{
		ID:     id,
		Kind:   kind,
		Title:  title,
		Detail: detail,
		State:  state,
	}
}

func (e *Engine) invokeAssistChat(ctx context.Context, instanceID, model, systemPrompt, prompt string, onStream func(AssistEvent)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	ictx := plugin.InvokeContext{}
	if onStream != nil {
		ictx.Progress = func(data map[string]any) {
			ev := AssistEvent{}
			ev.Text, _ = data["text"].(string)
			ev.Delta, _ = data["delta"].(string)
			ev.Thinking, _ = data["thinking"].(string)
			ev.ThinkingDelta, _ = data["thinking_delta"].(string)
			if status, _ := data["status"].(string); status != "" {
				ev.Message = status
			} else if msg, _ := data["message"].(string); msg != "" {
				ev.Message = msg
			}
			ev.Step = parseAssistStep(data["step"])
			if ev.Text != "" || ev.Delta != "" || ev.Thinking != "" || ev.ThinkingDelta != "" || ev.Message != "" || ev.Step != nil {
				onStream(ev)
			}
		}
	}
	params := map[string]any{
		"prompt":        prompt,
		"system_prompt": systemPrompt,
		"new_session":   true,
	}
	if model != "" {
		params["model"] = model
	}
	out, err := e.Invoke(ctx, instanceID, "chat", params, ictx)
	if err != nil {
		return "", err
	}
	text, _ := out["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("AI 没有返回内容")
	}
	return text, nil
}

func pluginHasAction(m plugin.Manifest, name string) bool {
	for _, a := range m.Actions {
		if a.Name == name {
			return true
		}
	}
	return false
}

func actionRequiresField(m plugin.Manifest, action, field string) bool {
	for _, a := range m.Actions {
		if a.Name != action || a.Params == nil {
			continue
		}
		switch reqs := a.Params["required"].(type) {
		case []any:
			for _, r := range reqs {
				if s, ok := r.(string); ok && s == field {
					return true
				}
			}
		case []string:
			if slices.Contains(reqs, field) {
				return true
			}
		}
	}
	return false
}

func normalizeAssistMessages(in []AssistMessage) []AssistMessage {
	out := make([]AssistMessage, 0, len(in))
	for _, m := range in {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role != "assistant" {
			role = "user"
		}
		out = append(out, AssistMessage{Role: role, Content: content})
	}
	if len(out) > 20 {
		out = out[len(out)-20:]
	}
	return out
}

func formatAssistConversation(msgs []AssistMessage) string {
	if len(msgs) == 1 {
		return msgs[0].Content
	}
	var b strings.Builder
	b.WriteString("以下是之前与用户的对话记录：\n")
	for _, m := range msgs[:len(msgs)-1] {
		who := "用户"
		if m.Role == "assistant" {
			who = "助手"
		}
		b.WriteString(who)
		b.WriteString("：")
		b.WriteString(trimRunes(m.Content, 1200))
		b.WriteString("\n\n")
	}
	b.WriteString("用户最新请求：\n")
	b.WriteString(msgs[len(msgs)-1].Content)
	return b.String()
}

func buildAssistRepairPrompt(originalPrompt, rawOutput string, valErr error) string {
	return fmt.Sprintf(
		"%s\n\n你上一次的输出：\n%s\n\n规则校验失败，错误信息：%s\n\n请只修复上述问题并重新输出完整有效的 cat-rule JSON 代码块（保留简洁中文说明）。",
		originalPrompt,
		trimRunes(rawOutput, 4000),
		valErr.Error(),
	)
}

func (e *Engine) buildAssistContext(req AssistRequest) string {
	var b strings.Builder

	instances := e.Instances()
	connList := make([]map[string]any, 0, len(instances))
	usedPlugins := map[string]bool{}
	for _, inst := range instances {
		usedPlugins[inst.Plugin] = true
		m, _ := e.Plugin(inst.Plugin)
		item := map[string]any{
			"id":           inst.ID,
			"name":         inst.Name,
			"plugin":       inst.Plugin,
			"plugin_name":  m.Name,
			"category":     m.Category,
			"capabilities": m.Capabilities,
			"status":       inst.Status,
		}
		if len(m.Events) > 0 {
			evList := make([]map[string]string, 0, len(m.Events))
			for _, ev := range m.Events {
				evList = append(evList, map[string]string{"type": ev.Type, "title": ev.Title})
			}
			item["events"] = evList
		}
		if m.TriggerParams != nil {
			item["trigger_params"] = compactSchema(m.TriggerParams)
		}
		if len(m.Actions) > 0 {
			acts := make([]map[string]any, 0, len(m.Actions))
			for _, a := range m.Actions {
				act := map[string]any{"name": a.Name, "title": a.Title}
				if a.Description != "" {
					act["description"] = a.Description
				}
				if a.Params != nil {
					act["params"] = compactSchema(a.Params)
				}
				acts = append(acts, act)
			}
			item["actions"] = acts
		}
		if inst.ID == strings.TrimSpace(req.Instance) && strings.TrimSpace(req.Model) != "" {
			item["selected_model"] = strings.TrimSpace(req.Model)
		}
		connList = append(connList, item)
	}
	writeContextJSON(&b, "已有接入（只能使用这里的 id 与动作）", connList)

	var available []map[string]string
	for _, p := range e.Plugins() {
		if usedPlugins[p.ID] || p.Singleton || p.DefaultInstance {
			continue
		}
		available = append(available, map[string]string{
			"plugin":   p.ID,
			"name":     p.Name,
			"category": p.Category,
		})
	}
	if len(available) > 0 {
		writeContextJSON(&b, "未接入的已安装插件（仅供提醒用户接入，不能直接用作 instance id）", available)
	}

	if req.Rule != nil {
		writeContextJSON(&b, "当前编辑器中的规则草稿", stripRuleMeta(req.Rule))
	}

	samples, convs := e.collectAssistEvents(req.Rule)
	if len(convs) > 0 {
		writeContextJSON(&b, "最近出现过的会话（填写 conversation_id / chat_id 时可直接选用）", convs)
	}
	if len(samples) > 0 {
		writeContextJSON(&b, "最近收到的事件样本（供编写条件表达式与模板字段参考）", samples)
	}

	if req.Trial != nil {
		trialInfo := map[string]any{}
		if req.Trial.Error != "" {
			trialInfo["error"] = req.Trial.Error
		}
		eventID := strings.TrimSpace(req.Trial.EventID)
		if req.Trial.Run != nil {
			r := *req.Trial.Run
			r.Rule = nil
			trialInfo["matched"] = true
			trialInfo["run"] = r
			if eventID == "" {
				eventID = r.EventID
			}
		} else if req.Trial.Error == "" {
			trialInfo["matched"] = false
		}
		if req.Trial.Event != nil {
			trialInfo["event"] = compactEvent(req.Trial.Event)
		} else if eventID != "" && e.Store != nil {
			if ev, err := e.Store.GetEvent(eventID); err == nil {
				trialInfo["event"] = compactEvent(ev)
			}
		}
		if len(trialInfo) > 0 {
			writeContextJSON(&b, "当前试运行结果（排查问题时优先参考）", trialInfo)
		}
	}

	return b.String()
}

func writeContextJSON(b *strings.Builder, title string, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	b.WriteString("## ")
	b.WriteString(title)
	b.WriteString("\n")
	b.Write(raw)
	b.WriteString("\n\n")
}

func compactSchema(schema map[string]any) map[string]any {
	props, _ := schema["properties"].(map[string]any)
	if len(props) == 0 {
		return nil
	}
	required := map[string]bool{}
	if reqs, ok := schema["required"].([]any); ok {
		for _, r := range reqs {
			if s, ok := r.(string); ok {
				required[s] = true
			}
		}
	} else if reqs, ok := schema["required"].([]string); ok {
		for _, s := range reqs {
			required[s] = true
		}
	}
	out := make(map[string]any, len(props))
	for k, v := range props {
		pm, ok := v.(map[string]any)
		if !ok {
			continue
		}
		entry := map[string]any{}
		if t, ok := pm["type"].(string); ok && t != "" {
			entry["type"] = t
		}
		if title, ok := pm["title"].(string); ok && title != "" {
			entry["title"] = title
		}
		if desc, ok := pm["description"].(string); ok && desc != "" {
			entry["desc"] = trimRunes(desc, 120)
		}
		if en, ok := pm["enum"]; ok {
			entry["enum"] = en
		}
		if def, ok := pm["default"]; ok {
			entry["default"] = def
		}
		if required[k] {
			entry["required"] = true
		}
		out[k] = entry
	}
	return out
}

func stripRuleMeta(r *rules.Rule) map[string]any {
	if r == nil {
		return nil
	}
	out := map[string]any{
		"name":    r.Name,
		"enabled": r.Enabled,
	}
	if r.Graph != nil {
		nodes := make([]map[string]any, 0, len(r.Graph.Nodes))
		for _, n := range r.Graph.Nodes {
			raw, _ := json.Marshal(n)
			var m map[string]any
			if json.Unmarshal(raw, &m) == nil {
				delete(m, "meta")
				nodes = append(nodes, m)
			}
		}
		edges := r.Graph.Edges
		if edges == nil {
			edges = []rules.Edge{}
		}
		out["graph"] = map[string]any{"nodes": nodes, "edges": edges}
	}
	return out
}

func (e *Engine) collectAssistEvents(draft *rules.Rule) ([]map[string]any, []map[string]string) {
	if e.Store == nil {
		return nil, nil
	}
	recent, err := e.Store.ListEvents(store.EventFilter{Limit: 40})
	if err != nil {
		recent = nil
	}
	storedLabels, _ := e.Store.ListLabels("")
	labelIdx := BuildLabelIndex(storedLabels)
	if len(recent) == 0 && len(storedLabels) == 0 {
		return nil, nil
	}

	preferred := map[string]bool{}
	if draft != nil && draft.Graph != nil {
		for _, n := range draft.Graph.Nodes {
			if n.Kind == rules.KindTrigger {
				for _, s := range n.Sources {
					preferred[s] = true
				}
			}
		}
	}

	var samples []map[string]any
	seenEvent := map[string]bool{}
	perSource := map[string]int{}

	addSample := func(ev *event.Event, maxPerSource int) {
		if len(samples) >= 8 || seenEvent[ev.ID] || perSource[ev.Source] >= maxPerSource {
			return
		}
		seenEvent[ev.ID] = true
		perSource[ev.Source]++
		samples = append(samples, compactEventWithLabels(ev, labelIdx))
	}

	if len(preferred) > 0 {
		for i := range recent {
			if preferred[recent[i].Source] {
				addSample(&recent[i], 3)
			}
		}
	}
	for i := range recent {
		addSample(&recent[i], 2)
	}

	var convs []map[string]string
	seenConv := map[string]bool{}
	for i := range recent {
		ev := &recent[i]
		if ev.Conversation == nil || ev.Conversation.ID == "" {
			continue
		}
		key := ev.Source + "|" + ev.Conversation.ID
		if seenConv[key] {
			continue
		}
		seenConv[key] = true
		item := map[string]string{
			"source": ev.Source,
			"id":     ev.Conversation.ID,
		}
		actorID := ""
		if ev.Actor != nil {
			actorID = ev.Actor.ID
		}
		if label := labelIdx.Conversation(ev.Source, ev.Conversation.ID, ev.Conversation.Kind, actorID); label != "" {
			item["label"] = label
		}
		if ev.Conversation.Name != "" {
			item["name"] = ev.Conversation.Name
		}
		if ev.Conversation.Kind != "" {
			item["kind"] = ev.Conversation.Kind
		}
		convs = append(convs, item)
		if len(convs) >= 12 {
			break
		}
	}
	for _, l := range storedLabels {
		if l.Kind != LabelKindConversation || len(convs) >= 16 {
			continue
		}
		key := l.Source + "|" + l.ID
		if seenConv[key] {
			continue
		}
		seenConv[key] = true
		convs = append(convs, map[string]string{
			"source": l.Source,
			"id":     l.ID,
			"label":  l.Name,
		})
	}

	return samples, convs
}

func compactEvent(ev *event.Event) map[string]any {
	return compactEventWithLabels(ev, nil)
}

func compactEventWithLabels(ev *event.Event, labels LabelIndex) map[string]any {
	out := map[string]any{
		"id":     ev.ID,
		"source": ev.Source,
		"type":   ev.Type,
	}
	if ev.Conversation != nil {
		conv := map[string]any{"id": ev.Conversation.ID}
		if ev.Conversation.Kind != "" {
			conv["kind"] = ev.Conversation.Kind
		}
		if ev.Conversation.Name != "" {
			conv["name"] = ev.Conversation.Name
		}
		actorID := ""
		if ev.Actor != nil {
			actorID = ev.Actor.ID
		}
		if label := labels.Conversation(ev.Source, ev.Conversation.ID, ev.Conversation.Kind, actorID); label != "" {
			conv["label"] = label
		}
		out["conversation"] = conv
	}
	if ev.Actor != nil {
		actor := map[string]any{"id": ev.Actor.ID}
		if ev.Actor.Name != "" {
			actor["name"] = ev.Actor.Name
		}
		if ev.Actor.IsBot {
			actor["is_bot"] = true
		}
		if label := labels.Actor(ev.Source, ev.Actor.ID, ev.Conversation); label != "" {
			actor["label"] = label
		}
		out["actor"] = actor
	}
	if len(ev.Payload) > 0 {
		out["payload"] = trimValue(ev.Payload, 0)
	}
	return out
}

func trimValue(v any, depth int) any {
	if depth > 3 {
		return "…"
	}
	switch x := v.(type) {
	case string:
		return trimRunes(x, 240)
	case map[string]any:
		out := make(map[string]any, min(len(x), 16))
		n := 0
		for k, val := range x {
			if n >= 16 {
				break
			}
			out[k] = trimValue(val, depth+1)
			n++
		}
		return out
	case []any:
		limit := min(len(x), 5)
		out := make([]any, limit)
		for i := 0; i < limit; i++ {
			out[i] = trimValue(x[i], depth+1)
		}
		return out
	default:
		return v
	}
}

func trimRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

type fencedBlock struct {
	lang  string
	body  string
	start int
	end   int
}

func findFencedBlocks(text string) []fencedBlock {
	var blocks []fencedBlock
	pos := 0
	inFence := false
	lang := ""
	fenceStart := 0
	bodyStart := 0

	for pos <= len(text) {
		lineEnd := strings.IndexByte(text[pos:], '\n')
		var line string
		var nextPos int
		if lineEnd < 0 {
			line = text[pos:]
			nextPos = len(text) + 1
		} else {
			line = text[pos : pos+lineEnd]
			nextPos = pos + lineEnd + 1
		}
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if strings.HasPrefix(trimmed, "```") {
				inFence = true
				lang = strings.ToLower(strings.TrimSpace(trimmed[3:]))
				fenceStart = pos
				bodyStart = min(nextPos, len(text))
			}
		} else if trimmed == "```" {
			end := pos + len(line)
			if lineEnd >= 0 {
				end = pos + lineEnd
			}
			blocks = append(blocks, fencedBlock{
				lang:  lang,
				body:  strings.TrimSpace(text[bodyStart:pos]),
				start: fenceStart,
				end:   end,
			})
			inFence = false
		}
		pos = nextPos
	}
	if inFence {
		blocks = append(blocks, fencedBlock{
			lang:  lang,
			body:  strings.TrimSpace(text[bodyStart:]),
			start: fenceStart,
			end:   len(text),
		})
	}
	return blocks
}

func parseAssistOutput(raw string) (reply string, rule *rules.Rule, hasEnabled bool, hasBlock bool, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil, false, false, nil
	}

	blocks := findFencedBlocks(trimmed)
	var chosen *fencedBlock
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].lang == "cat-rule" {
			chosen = &blocks[i]
			break
		}
	}
	if chosen == nil {
		for i := len(blocks) - 1; i >= 0; i-- {
			if (blocks[i].lang == "json" || blocks[i].lang == "") && strings.Contains(blocks[i].body, `"graph"`) {
				chosen = &blocks[i]
				break
			}
		}
	}

	if chosen != nil {
		prose := strings.TrimSpace(strings.TrimSpace(trimmed[:chosen.start]) + "\n\n" + strings.TrimSpace(trimmed[chosen.end:]))
		r, enabledSet, perr := decodeAssistRule(chosen.body)
		return prose, r, enabledSet, true, perr
	}

	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") && strings.Contains(trimmed, `"graph"`) {
		r, enabledSet, perr := decodeAssistRule(trimmed)
		return "", r, enabledSet, true, perr
	}

	return trimmed, nil, false, false, nil
}

func decodeAssistRule(body string) (*rules.Rule, bool, error) {
	var env map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &env); err != nil {
		return nil, false, fmt.Errorf("规则 JSON 格式有误：%w", err)
	}
	target := []byte(body)
	if inner, ok := env["rule"]; ok && len(inner) > 0 && env["graph"] == nil {
		target = inner
		env = map[string]json.RawMessage{}
		_ = json.Unmarshal(target, &env)
	}
	_, enabledSet := env["enabled"]
	var r rules.Rule
	if err := json.Unmarshal(target, &r); err != nil {
		return nil, false, fmt.Errorf("规则结构解析失败：%w", err)
	}
	return &r, enabledSet, nil
}

func normalizeAssistRule(r *rules.Rule, base *rules.Rule, hasEnabled bool) {
	if r == nil {
		return
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" && base != nil {
		r.Name = base.Name
	}
	if r.Name == "" {
		r.Name = "AI 生成的规则"
	}
	if !hasEnabled {
		if base != nil {
			r.Enabled = base.Enabled
		} else {
			r.Enabled = true
		}
	}
	if base != nil {
		r.ID = base.ID
	}
	r.Condition = ""
	r.Steps = []rules.Step{}
	if r.Graph == nil {
		return
	}
	if r.Graph.Edges == nil {
		r.Graph.Edges = []rules.Edge{}
	}
	for i := range r.Graph.Nodes {
		n := &r.Graph.Nodes[i]
		n.ID = strings.TrimSpace(n.ID)
		n.Kind = strings.TrimSpace(n.Kind)
		n.Instance = strings.TrimSpace(n.Instance)
		n.Action = strings.TrimSpace(n.Action)
		switch n.Kind {
		case rules.KindTrigger:
			n.Instance = ""
			n.Action = ""
			if n.Sources == nil {
				n.Sources = []string{}
			}
			if n.Types == nil {
				n.Types = []string{}
			}
		case rules.KindCondition:
			if n.Instance != "" && n.Action == "" {
				n.Action = rules.JudgeAction
			}
		case rules.KindAction:
			if n.Params == nil {
				n.Params = map[string]any{}
			}
		}
	}
}

func (e *Engine) validateAssistRule(r *rules.Rule) error {
	if r == nil || r.Graph == nil || len(r.Graph.Nodes) == 0 {
		return errors.New("规则缺少 graph 或节点为空")
	}

	instances := map[string]InstanceView{}
	for _, inst := range e.Instances() {
		instances[inst.ID] = inst
	}

	triggers := 0
	var triggerSources []string
	hasWildcardTrigger := false
	for _, n := range r.Graph.Nodes {
		if n.Kind != rules.KindTrigger {
			continue
		}
		triggers++
		if len(n.Sources) == 0 {
			hasWildcardTrigger = true
		}
		for _, src := range n.Sources {
			if src == event.SelfSource {
				triggerSources = append(triggerSources, src)
				continue
			}
			inst, ok := instances[src]
			if !ok {
				return fmt.Errorf("触发节点 %s 引用了不存在的接入：%s", n.ID, src)
			}
			m, _ := e.Plugin(inst.Plugin)
			if !slices.Contains(m.Capabilities, plugin.CapSource) {
				return fmt.Errorf("触发节点 %s 的接入「%s」不能作为事件来源", n.ID, inst.Name)
			}
			triggerSources = append(triggerSources, src)
		}
	}
	if triggers == 0 {
		return errors.New("规则至少需要一个 trigger 节点")
	}

	sourceSupportsAction := func(actionName string) bool {
		if hasWildcardTrigger {
			for _, inst := range instances {
				if inst.ID == event.SelfSource {
					continue
				}
				m, _ := e.Plugin(inst.Plugin)
				if slices.Contains(m.Capabilities, plugin.CapSource) && pluginHasAction(m, actionName) {
					return true
				}
			}
			return false
		}
		for _, src := range triggerSources {
			inst, ok := instances[src]
			if !ok {
				continue
			}
			m, _ := e.Plugin(inst.Plugin)
			if pluginHasAction(m, actionName) {
				return true
			}
		}
		return false
	}

	for _, n := range r.Graph.Nodes {
		switch n.Kind {
		case rules.KindCondition:
			if n.Instance != "" {
				inst, ok := instances[n.Instance]
				if !ok {
					return fmt.Errorf("条件节点 %s 引用了不存在的接入：%s", n.ID, n.Instance)
				}
				m, _ := e.Plugin(inst.Plugin)
				if !pluginHasAction(m, n.Action) {
					return fmt.Errorf("条件节点 %s 的接入「%s」不支持动作 %s", n.ID, inst.Name, n.Action)
				}
				if err := validateTemplates(n.Params); err != nil {
					return fmt.Errorf("条件节点 %s 参数模板有误：%w", n.ID, err)
				}
			}
		case rules.KindAction:
			if n.Instance == "" || n.Action == "" {
				return fmt.Errorf("动作节点 %s 缺少目标接入或动作名", n.ID)
			}
			if n.Instance == rules.SourceInstance {
				if !sourceSupportsAction(n.Action) {
					return fmt.Errorf("动作节点 %s 使用了 $source，但触发来源不支持动作 %s", n.ID, n.Action)
				}
			} else {
				inst, ok := instances[n.Instance]
				if !ok {
					return fmt.Errorf("动作节点 %s 引用了不存在的接入：%s", n.ID, n.Instance)
				}
				m, _ := e.Plugin(inst.Plugin)
				if !pluginHasAction(m, n.Action) {
					return fmt.Errorf("动作节点 %s 的接入「%s」不支持动作 %s", n.ID, inst.Name, n.Action)
				}
			}
			if err := validateTemplates(n.Params); err != nil {
				return fmt.Errorf("动作节点 %s 参数模板有误：%w", n.ID, err)
			}
		}
	}
	if _, err := rules.Compile(*r); err != nil {
		return err
	}
	return nil
}

func validateTemplates(v any) error {
	switch t := v.(type) {
	case string:
		rest := t
		for {
			i := strings.Index(rest, "{{")
			if i < 0 {
				return nil
			}
			j := strings.Index(rest[i:], "}}")
			if j < 0 {
				return errors.New("模板缺少闭合的 }}")
			}
			code := strings.TrimSpace(rest[i+2 : i+j])
			if code == "" {
				return errors.New("模板表达式为空")
			}
			if _, err := expr.Compile(code, expr.AllowUndefinedVariables()); err != nil {
				return err
			}
			rest = rest[i+j+2:]
		}
	case map[string]any:
		for k, val := range t {
			if err := validateTemplates(val); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
	case []any:
		for _, val := range t {
			if err := validateTemplates(val); err != nil {
				return err
			}
		}
	}
	return nil
}

func keepAssistLayout(r, old *rules.Rule) {
	if r == nil || old == nil {
		return
	}
	if r.Meta == nil && old.Meta != nil {
		r.Meta = old.Meta
	}
	if r.Graph == nil || old.Graph == nil {
		return
	}
	for i := range r.Graph.Nodes {
		n := &r.Graph.Nodes[i]
		j := slices.IndexFunc(old.Graph.Nodes, func(o rules.Node) bool { return o.ID == n.ID && o.Kind == n.Kind })
		if j < 0 || n.Meta != nil || old.Graph.Nodes[j].Meta == nil {
			continue
		}
		o := &old.Graph.Nodes[j]
		meta := map[string]any{}
		if x, ok := o.Meta["x"]; ok {
			meta["x"] = x
		}
		if y, ok := o.Meta["y"]; ok {
			meta["y"] = y
		}
		if n.Kind == rules.KindCondition && n.Condition == o.Condition && n.Instance == o.Instance {
			if b, ok := o.Meta["builder"]; ok {
				meta["builder"] = b
			}
		}
		if len(meta) > 0 {
			n.Meta = meta
		}
	}
}

func (e *Engine) assistWarnings(r *rules.Rule) []string {
	if r == nil || r.Graph == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	check := func(id string) {
		if id == "" || id == rules.SourceInstance || id == event.SelfSource || seen[id] {
			return
		}
		seen[id] = true
		inst, ok := e.Instance(id)
		if !ok {
			return
		}
		if inst.Status == StatusStopped {
			out = append(out, fmt.Sprintf("接入「%s」当前已停用，保存前请先启用它", inst.Name))
		} else if inst.Status == StatusError {
			out = append(out, fmt.Sprintf("接入「%s」当前状态异常：%s", inst.Name, inst.Error))
		}
	}
	for _, n := range r.Graph.Nodes {
		if n.Kind == rules.KindTrigger {
			for _, src := range n.Sources {
				check(src)
			}
		} else {
			check(n.Instance)
		}
	}
	return out
}
