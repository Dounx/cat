package cat

import (
	"time"

	"github.com/dounx/cat/sdk/go/jsonrpc"
)

const ProtocolVersion = 1

type Conversation struct {
	ID   string `json:"id"`
	Kind string `json:"kind,omitempty"`
	Name string `json:"name,omitempty"`
}

type Actor struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	IsBot bool   `json:"is_bot,omitempty"`
}

type Event struct {
	ID           string         `json:"id,omitempty"`
	Source       string         `json:"source,omitempty"`
	Plugin       string         `json:"plugin,omitempty"`
	Type         string         `json:"type"`
	Time         *time.Time     `json:"time,omitempty"`
	Conversation *Conversation  `json:"conversation,omitempty"`
	Actor        *Actor         `json:"actor,omitempty"`
	Payload      map[string]any `json:"payload,omitempty"`
	Raw          any            `json:"raw,omitempty"`
	Triggers     []string       `json:"triggers,omitempty"`
}

type Trigger struct {
	ID     string         `json:"id"`
	Params map[string]any `json:"params"`
}

type ActionContext struct {
	Event  *Event `json:"event,omitempty"`
	RuleID string `json:"rule_id,omitempty"`
	RunID  string `json:"run_id,omitempty"`
	StepID string `json:"step_id,omitempty"`
	CallID string `json:"call_id,omitempty"`

	conn *jsonrpc.Conn
}

func (c ActionContext) CanProgress() bool {
	return c.conn != nil && c.CallID != ""
}

func (c ActionContext) Progress(data map[string]any) {
	if c.conn == nil || c.CallID == "" {
		return
	}
	payload := make(map[string]any, len(data)+1)
	for k, v := range data {
		payload[k] = v
	}
	payload["call_id"] = c.CallID
	_ = c.conn.Notify("action.progress", payload)
}

func (c ActionContext) Stream(text, delta string) {
	c.Progress(map[string]any{"text": text, "delta": delta})
}

type IngressRequest struct {
	Method  string              `json:"method"`
	Path    string              `json:"path"`
	Query   map[string][]string `json:"query,omitempty"`
	Headers map[string]string   `json:"headers,omitempty"`
	Body    []byte              `json:"body,omitempty"`
}

type IngressResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
}

const (
	StepInfo     = "info"
	StepProgress = "progress"
	StepQRCode   = "qrcode"
	StepLink     = "link"
	StepForm     = "form"
	StepConfirm  = "confirm"
)

type Step struct {
	Kind        string         `json:"kind"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Text        string         `json:"text,omitempty"`
	Image       string         `json:"image,omitempty"`
	URL         string         `json:"url,omitempty"`
	Progress    float64        `json:"progress,omitempty"`
	Schema      map[string]any `json:"schema,omitempty"`
	Values      map[string]any `json:"values,omitempty"`
	Danger      bool           `json:"danger,omitempty"`
	Notice      string         `json:"notice,omitempty"`
}
