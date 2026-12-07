package builtin

import (
	"github.com/dounx/cat/core/event"
	"github.com/dounx/cat/core/plugin"
)

type Entry struct {
	Manifest plugin.Manifest
	Factory  plugin.Factory
}

func All() []Entry {
	return []Entry{webhookEntry(), websocketEntry(), httpEntry(), shellEntry(), collectEntry(), cooldownEntry(), stateEntry(), delayEntry(), approvalEntry(), notifyEntry(), selfEntry()}
}

const (
	SelfID    = event.SelfSource
	RunFailed = "run.failed"
)

func selfEntry() Entry {
	return Entry{
		Manifest: plugin.Manifest{
			ID: SelfID, Name: "Cat", Version: "1.0.0", Builtin: true, Singleton: true, Icon: "cat",
			Category:     plugin.CategoryMonitor,
			Description:  "Cat 自己的事：某条规则运行失败了。",
			Capabilities: []string{plugin.CapSource},
			Events:       []plugin.EventSpec{{Type: RunFailed, Title: "规则运行失败"}},
		},
		Factory: func(map[string]any) (plugin.Instance, error) { return plugin.Base{}, nil },
	}
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func num(m map[string]any, key string, def float64) float64 {
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return def
}
