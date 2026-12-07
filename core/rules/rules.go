package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"

	"github.com/dounx/cat/core/event"
)

const SourceInstance = "$source"

type Step struct {
	ID               string         `json:"id"`
	Instance         string         `json:"instance"`
	Action           string         `json:"action"`
	Params           map[string]any `json:"params,omitempty"`
	ContinueOnError  bool           `json:"continue_on_error,omitempty"`
	TimeoutSeconds   int            `json:"timeout_seconds,omitempty"`
	Retries          int            `json:"retries,omitempty"`
	RetryWaitSeconds int            `json:"retry_wait_seconds,omitempty"`
	StreamReply      bool           `json:"stream_reply,omitempty"`
}

type Rule struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Enabled   bool           `json:"enabled"`
	Sources   []string       `json:"sources,omitempty"`
	Types     []string       `json:"types,omitempty"`
	Condition string         `json:"condition,omitempty"`
	Steps     []Step         `json:"steps"`
	Graph     *Graph         `json:"graph,omitempty"`
	Meta      map[string]any `json:"meta,omitempty"`
}

type Trigger struct {
	ID     string         `json:"id"`
	Params map[string]any `json:"params"`
}

type Asked struct {
	Trigger
	Node    string
	Sources []string
}

func TriggerParams(params map[string]any) map[string]any {
	var out map[string]any
	for k, v := range params {
		if s, ok := v.(string); ok {
			v = strings.TrimSpace(s)
		}
		if v == nil || v == "" {
			continue
		}
		if out == nil {
			out = map[string]any{}
		}
		out[k] = v
	}
	return out
}

func TriggerID(params map[string]any) string {
	params = TriggerParams(params)
	if params == nil {
		return ""
	}
	b, _ := json.Marshal(params)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}

func (r *Rule) Asks() []Asked {
	if r.Graph == nil {
		return nil
	}
	var out []Asked
	for i := range r.Graph.Nodes {
		n := &r.Graph.Nodes[i]
		if id := n.TriggerID(); id != "" {
			out = append(out, Asked{Trigger: Trigger{ID: id, Params: TriggerParams(n.Params)}, Node: n.ID, Sources: n.Sources})
		}
	}
	return out
}

func Env(ev *event.Event, steps map[string]any) map[string]any {
	m := ev.Map()
	env := map[string]any{"event": m, "steps": steps, "loop": 0}
	if steps == nil {
		env["steps"] = map[string]any{}
	}
	for _, k := range []string{"id", "source", "plugin", "type", "time", "conversation", "actor", "payload", "raw"} {
		env[k] = m[k]
	}
	return env
}

var compileOpts = []expr.Option{expr.AllowUndefinedVariables()}

func CompileCondition(src string) (*vm.Program, error) {
	if strings.TrimSpace(src) == "" {
		return nil, nil
	}
	return expr.Compile(src, append(compileOpts, expr.AsBool())...)
}

func Eval(src string, env map[string]any) (any, error) {
	p, err := expr.Compile(src, compileOpts...)
	if err != nil {
		return nil, err
	}
	return expr.Run(p, env)
}

type Compiled struct {
	Rule
	cond  *vm.Program
	graph *compiledGraph
}

func Compile(r Rule) (*Compiled, error) {
	p, err := CompileCondition(r.Condition)
	if err != nil {
		return nil, fmt.Errorf("condition: %w", err)
	}
	c := &Compiled{Rule: r, cond: p}
	if r.Graph != nil {
		if c.graph, err = compileGraph(r.Graph); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Compiled) Scope(ev *event.Event) bool {
	if c.graph != nil && len(c.graph.triggers) > 0 {
		return len(c.graph.starts(ev)) > 0
	}
	return inScope(c.Sources, c.Types, ev)
}

func inScope(sources, types []string, ev *event.Event) bool {
	if len(sources) == 0 && ev.Source == event.SelfSource {
		return false
	}
	if len(sources) > 0 && !contains(sources, ev.Source) {
		return false
	}
	if len(types) == 0 {
		return true
	}
	for _, t := range types {
		if ok, _ := path.Match(t, ev.Type); ok || t == ev.Type {
			return true
		}
	}
	return false
}

func (c *Compiled) Match(ev *event.Event) (bool, error) {
	if !c.Scope(ev) {
		return false, nil
	}
	if c.graph != nil {
		return c.graph.reaches(ev)
	}
	if c.cond == nil {
		return true, nil
	}
	out, err := expr.Run(c.cond, Env(ev, nil))
	if err != nil {
		return false, err
	}
	b, _ := out.(bool)
	return b, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func Render(v any, env map[string]any) (any, error) {
	switch t := v.(type) {
	case string:
		return renderString(t, env)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			r, err := Render(val, env)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", k, err)
			}
			out[k] = r
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			r, err := Render(val, env)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	}
	return v, nil
}

func renderString(s string, env map[string]any) (any, error) {
	if !strings.Contains(s, "{{") {
		return s, nil
	}
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}") && strings.Count(trimmed, "{{") == 1 {
		return Eval(strings.TrimSpace(trimmed[2:len(trimmed)-2]), env)
	}
	var b strings.Builder
	rest := s
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		j := strings.Index(rest[i:], "}}")
		if j < 0 {
			return nil, fmt.Errorf("unclosed {{ in template")
		}
		b.WriteString(rest[:i])
		val, err := Eval(strings.TrimSpace(rest[i+2:i+j]), env)
		if err != nil {
			return nil, err
		}
		if val != nil {
			fmt.Fprint(&b, val)
		}
		rest = rest[i+j+2:]
	}
	return b.String(), nil
}
