package engine

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dounx/cat/core/event"
	"github.com/dounx/cat/core/store"
)

const (
	LabelKindConversation = "conversation"
	LabelKindActor        = "actor"
	maxLabelRunes         = 80
)

type labelKey struct {
	source string
	kind   string
	id     string
}

type LabelIndex map[labelKey]string

func BuildLabelIndex(list []store.IdentityLabel) LabelIndex {
	idx := make(LabelIndex, len(list))
	for _, l := range list {
		if l.Source != "" && l.Kind != "" && l.ID != "" && l.Name != "" {
			idx[labelKey{source: l.Source, kind: l.Kind, id: l.ID}] = l.Name
		}
	}
	return idx
}

func (idx LabelIndex) Conversation(source, convID, kind, actorID string) string {
	if len(idx) == 0 || source == "" {
		return ""
	}
	if convID != "" {
		if name := idx[labelKey{source: source, kind: LabelKindConversation, id: convID}]; name != "" {
			return name
		}
	}
	if kind == "private" && actorID != "" {
		if name := idx[labelKey{source: source, kind: LabelKindActor, id: actorID}]; name != "" {
			return name
		}
	}
	return ""
}

func (idx LabelIndex) Actor(source, actorID string, conv *event.Conversation) string {
	if len(idx) == 0 || source == "" {
		return ""
	}
	if actorID != "" {
		if name := idx[labelKey{source: source, kind: LabelKindActor, id: actorID}]; name != "" {
			return name
		}
	}
	if conv != nil && conv.Kind == "private" && conv.ID != "" {
		if name := idx[labelKey{source: source, kind: LabelKindConversation, id: conv.ID}]; name != "" {
			return name
		}
	}
	return ""
}

func validateLabelTarget(source, kind, id string) (string, string, string, error) {
	source = strings.TrimSpace(source)
	kind = strings.TrimSpace(kind)
	id = strings.TrimSpace(id)
	if source == "" {
		return "", "", "", errors.New("缺少所属接入")
	}
	if kind != LabelKindConversation && kind != LabelKindActor {
		return "", "", "", errors.New("备注类型应为 conversation 或 actor")
	}
	if id == "" {
		return "", "", "", errors.New("缺少会话或发送者标识")
	}
	return source, kind, id, nil
}

func (e *Engine) ListLabels(source string) ([]store.IdentityLabel, error) {
	if e.Store == nil {
		return []store.IdentityLabel{}, nil
	}
	return e.Store.ListLabels(strings.TrimSpace(source))
}

func (e *Engine) SetLabel(source, kind, id, name string) (store.IdentityLabel, error) {
	source, kind, id, err := validateLabelTarget(source, kind, id)
	if err != nil {
		return store.IdentityLabel{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		if err := e.Store.DeleteLabel(source, kind, id); err != nil {
			return store.IdentityLabel{}, err
		}
		e.Publish("labels", map[string]any{"source": source, "kind": kind, "id": id, "deleted": true})
		return store.IdentityLabel{Source: source, Kind: kind, ID: id}, nil
	}
	if utf8.RuneCountInString(name) > maxLabelRunes {
		return store.IdentityLabel{}, errors.New("备注名称不能超过 80 个字")
	}
	saved, err := e.Store.SaveLabel(store.IdentityLabel{
		Source:    source,
		Kind:      kind,
		ID:        id,
		Name:      name,
		UpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		return store.IdentityLabel{}, err
	}
	e.Publish("labels", saved)
	return saved, nil
}

func (e *Engine) DeleteLabel(source, kind, id string) error {
	source, kind, id, err := validateLabelTarget(source, kind, id)
	if err != nil {
		return err
	}
	if err := e.Store.DeleteLabel(source, kind, id); err != nil {
		return err
	}
	e.Publish("labels", map[string]any{"source": source, "kind": kind, "id": id, "deleted": true})
	return nil
}
