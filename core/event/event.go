package event

import (
	"encoding/json"
	"time"
)

const SelfSource = "cat"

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
	ID           string         `json:"id"`
	Source       string         `json:"source"`
	Plugin       string         `json:"plugin"`
	Type         string         `json:"type"`
	Time         time.Time      `json:"time"`
	Conversation *Conversation  `json:"conversation,omitempty"`
	Actor        *Actor         `json:"actor,omitempty"`
	Payload      map[string]any `json:"payload"`
	Raw          any            `json:"raw,omitempty"`
	Triggers     []string       `json:"triggers,omitempty"`
}

func (e *Event) Map() map[string]any {
	b, _ := json.Marshal(e)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	if m["payload"] == nil {
		m["payload"] = map[string]any{}
	}
	return m
}
