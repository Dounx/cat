package plugin

import (
	"context"
	"errors"

	"github.com/dounx/cat/core/event"
)

const (
	CapSource = "source"
	CapAction = "action"
)

const (
	CategoryChannel   = "channel"
	CategoryMonitor   = "monitor"
	CategoryProcessor = "processor"
)

func NormalizeCategory(c string) (string, bool) {
	switch c {
	case "", CategoryChannel:
		return CategoryChannel, true
	case CategoryMonitor, CategoryProcessor:
		return c, true
	}
	return c, false
}

func Categories() []string {
	return []string{CategoryChannel, CategoryMonitor, CategoryProcessor}
}

type ActionSpec struct {
	Name        string         `json:"name"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Params      map[string]any `json:"params,omitempty"`
}

type Trigger struct {
	ID     string         `json:"id"`
	Params map[string]any `json:"params"`
}

type EventSpec struct {
	Type  string `json:"type"`
	Title string `json:"title"`
}

type Manifest struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Description     string         `json:"description,omitempty"`
	Icon            string         `json:"icon,omitempty"`
	Category        string         `json:"category"`
	Capabilities    []string       `json:"capabilities"`
	ConfigSchema    map[string]any `json:"config_schema,omitempty"`
	Actions         []ActionSpec   `json:"actions,omitempty"`
	Events          []EventSpec    `json:"events,omitempty"`
	TriggerParams   map[string]any `json:"trigger_params,omitempty"`
	Singleton       bool           `json:"singleton,omitempty"`
	DefaultInstance bool           `json:"default_instance,omitempty"`
	Ingress         bool           `json:"ingress,omitempty"`
	IngressWhen     string         `json:"ingress_when,omitempty"`
	Setup           bool           `json:"setup,omitempty"`
	Builtin         bool           `json:"builtin"`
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

type InvokeContext struct {
	Event      *event.Event              `json:"event,omitempty"`
	RuleID     string                    `json:"rule_id,omitempty"`
	RuleName   string                    `json:"rule_name,omitempty"`
	RunID      string                    `json:"run_id,omitempty"`
	InstanceID string                    `json:"instance_id,omitempty"`
	StepID     string                    `json:"step_id,omitempty"`
	Progress   func(data map[string]any) `json:"-"`
}

var ErrHeld = errors.New("held")

var ErrGone = errors.New("the rule or the step is gone")

type Option struct {
	Value string `json:"value"`
	Title string `json:"title,omitempty"`
	Note  string `json:"note,omitempty"`
}

type Host interface {
	Emit(ev *event.Event) (id string, err error)
	Log(level, msg string)
	StateGet(key string) (string, bool)
	StateSet(key, value string) error
	DataDir() string
	InstanceID() string
	SetStatus(status, message string)
	TriggerErrors(errs map[string]string)
	Resume(ruleID, stepID, eventID string, output map[string]any) error
}

type Instance interface {
	Start(ctx context.Context, host Host) error
	Stop() error
	Invoke(ctx context.Context, action string, params map[string]any, ictx InvokeContext) (map[string]any, error)
	HandleIngress(ctx context.Context, req IngressRequest) (IngressResponse, error)
	Options(ctx context.Context, action, field string) ([]Option, error)
	SetTriggers(ctx context.Context, list []Trigger) error
}

type Factory func(config map[string]any) (Instance, error)

type Base struct{}

func (Base) Start(context.Context, Host) error { return nil }
func (Base) Stop() error                       { return nil }
func (Base) Invoke(_ context.Context, action string, _ map[string]any, _ InvokeContext) (map[string]any, error) {
	return nil, ErrUnknownAction(action)
}
func (Base) HandleIngress(context.Context, IngressRequest) (IngressResponse, error) {
	return IngressResponse{Status: 404}, nil
}

func (Base) Options(context.Context, string, string) ([]Option, error) { return nil, nil }
func (Base) SetTriggers(context.Context, []Trigger) error              { return nil }

type ErrUnknownAction string

func (e ErrUnknownAction) Error() string { return "unknown action: " + string(e) }
