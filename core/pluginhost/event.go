package pluginhost

import (
	"encoding/json"
	"errors"

	"github.com/dounx/cat/core/event"
)

func decodeEvent(raw json.RawMessage) (*event.Event, error) {
	var ev event.Event
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, err
	}
	if ev.Type == "" {
		return nil, errors.New("event type is required")
	}
	ev.ID, ev.Source, ev.Plugin = "", "", ""
	return &ev, nil
}
