package rules

import (
	"fmt"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/vm"

	"github.com/dounx/cat/core/event"
)

const (
	KindTrigger   = "trigger"
	KindCondition = "condition"
	KindAction    = "action"

	TriggerNode = "trigger"
	BranchElse  = "else"

	JudgeAction = "judge"
	JudgeYes    = "yes"
	JudgeNo     = "no"

	MaxLoops = 100
)

var ErrLoops = fmt.Errorf("循环超过 %d 次，已停下", MaxLoops)

type Node struct {
	Step
	Kind      string         `json:"kind"`
	Condition string         `json:"condition,omitempty"`
	Choices   []string       `json:"choices,omitempty"`
	Sources   []string       `json:"sources,omitempty"`
	Types     []string       `json:"types,omitempty"`
	Meta      map[string]any `json:"meta,omitempty"`
}

type Edge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Branch string `json:"branch,omitempty"`
}

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

type compiledGraph struct {
	triggers []*Node
	asks     map[string]string
	nodes    map[string]*Node
	conds    map[string]*vm.Program
	next     map[string][]Edge
}

func compileGraph(g *Graph) (*compiledGraph, error) {
	c := &compiledGraph{nodes: map[string]*Node{}, conds: map[string]*vm.Program{}, next: map[string][]Edge{}, asks: map[string]string{}}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.ID == "" || n.ID == TriggerNode {
			return nil, fmt.Errorf("节点标识无效：%q", n.ID)
		}
		if c.nodes[n.ID] != nil {
			return nil, fmt.Errorf("节点标识重复：%s", n.ID)
		}
		switch n.Kind {
		case KindCondition:
			for i, ch := range n.Choices {
				if strings.TrimSpace(ch) == "" || ch == BranchElse || contains(n.Choices[:i], ch) {
					return nil, fmt.Errorf("条件 %s 的选项无效：%q", n.ID, ch)
				}
			}
			if n.Judged() {
				break
			}
			var p *vm.Program
			var err error
			if len(n.Choices) > 0 && strings.TrimSpace(n.Condition) != "" {
				p, err = expr.Compile(n.Condition, compileOpts...)
			} else {
				p, err = CompileCondition(n.Condition)
			}
			if err != nil {
				return nil, fmt.Errorf("条件 %s: %w", n.ID, err)
			}
			c.conds[n.ID] = p
		case KindAction:
		case KindTrigger:
			if id := n.TriggerID(); id != "" {
				if len(n.Sources) == 0 {
					return nil, fmt.Errorf("触发 %s 填了要订阅的内容，需要选定来源", n.ID)
				}
				c.asks[n.ID] = id
			}
			c.triggers = append(c.triggers, n)
		default:
			return nil, fmt.Errorf("节点 %s 的类型无效：%q", n.ID, n.Kind)
		}
		c.nodes[n.ID] = n
	}
	for _, e := range g.Edges {
		from := c.nodes[e.From]
		if from == nil && e.From != TriggerNode {
			return nil, fmt.Errorf("连线的起点不存在：%s", e.From)
		}
		if c.nodes[e.To] == nil {
			return nil, fmt.Errorf("连线的终点不存在：%s", e.To)
		}
		if c.nodes[e.To].Kind == KindTrigger {
			return nil, fmt.Errorf("连线不能指向触发节点：%s", e.To)
		}
		if !validBranch(from, e.Branch) {
			return nil, fmt.Errorf("连线 %s → %s 的分支无效：%q", e.From, e.To, e.Branch)
		}
		c.next[e.From] = append(c.next[e.From], e)
	}
	const visiting, done = 1, 2
	state := map[string]int{}
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case visiting:
			return fmt.Errorf("循环里需要一个条件来决定何时停下（经过 %s）", id)
		case done:
			return nil
		}
		state[id] = visiting
		for _, e := range c.next[id] {
			if c.nodes[e.To].Kind == KindCondition {
				continue
			}
			if err := visit(e.To); err != nil {
				return err
			}
		}
		state[id] = done
		return nil
	}
	for i := range g.Nodes {
		if n := &g.Nodes[i]; n.Kind != KindCondition {
			if err := visit(n.ID); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

func (n *Node) Judged() bool { return n.Kind == KindCondition && n.Instance != "" }

func (n *Node) TriggerID() string {
	if n.Kind != KindTrigger {
		return ""
	}
	return TriggerID(n.Params)
}

func validBranch(from *Node, branch string) bool {
	if from == nil || from.Kind != KindCondition {
		return branch == ""
	}
	if branch == BranchElse {
		return true
	}
	if len(from.Choices) == 0 {
		return branch == ""
	}
	return contains(from.Choices, branch)
}

type Visit struct {
	Node   string `json:"node"`
	From   string `json:"from,omitempty"`
	Via    string `json:"via,omitempty"`
	Branch string `json:"branch,omitempty"`
	Value  any    `json:"value,omitempty"`
	Error  string `json:"error,omitempty"`
}

type Judge func(n *Node, env map[string]any) (any, error)

func (c *compiledGraph) decide(n *Node, env map[string]any, judge Judge) (string, any, error) {
	var out any = true
	var err error
	if n.Judged() {
		out, err = judge(n, env)
	} else if p := c.conds[n.ID]; p != nil {
		out, err = expr.Run(p, env)
	} else if len(n.Choices) > 0 {
		return BranchElse, nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	if len(n.Choices) == 0 {
		holds, _ := out.(bool)
		if holds {
			return "", true, nil
		}
		return BranchElse, false, nil
	}
	if s := fmt.Sprint(out); out != nil && contains(n.Choices, s) {
		return s, out, nil
	}
	return BranchElse, out, nil
}

func (c *compiledGraph) branches(id string) []string {
	var list []string
	for _, e := range c.next[id] {
		if !contains(list, e.Branch) {
			list = append(list, e.Branch)
		}
	}
	return list
}

type walker struct {
	c     *compiledGraph
	env   func() map[string]any
	act   func(Step, map[string]any) bool
	fail  func(id string, err error)
	judge Judge
	note  func(Visit)

	seen  map[string]bool
	path  []string
	jumps []jump
	loops int
}

type jump struct {
	wire Edge
	path []string
}

func (w *walker) follow(from, branch string) (found bool) {
	for _, e := range w.c.next[from] {
		if e.Branch != branch {
			continue
		}
		if w.seen[e.To] {
			if w.act != nil {
				w.back(e)
			}
			continue
		}
		w.seen[e.To] = true
		if w.enter(e) {
			found = true
			if w.act == nil {
				return true
			}
		}
	}
	return found
}

func (w *walker) back(e Edge) {
	for i, at := range w.path {
		if at != e.To {
			continue
		}
		for _, j := range w.jumps {
			if j.wire.To == e.To {
				return
			}
		}
		w.jumps = append(w.jumps, jump{wire: e, path: append([]string(nil), w.path[:i]...)})
		return
	}
}

func (w *walker) visit(v Visit) {
	if w.note != nil {
		w.note(v)
	}
}

func (w *walker) enter(by Edge) (found bool) {
	id := by.To
	w.path = append(w.path, id)
	defer func() { w.path = w.path[:len(w.path)-1] }()
	n := w.c.nodes[id]
	at := Visit{Node: id, From: by.From, Via: by.Branch}
	if n.Kind == KindAction {
		if w.act == nil {
			return true
		}
		w.visit(at)
		if w.act(n.Step, w.vars()) {
			w.follow(id, "")
		}
		return true
	}
	next := []string{""}
	switch {
	case n.Kind != KindCondition:
	case n.Judged() && w.judge == nil:
		next = w.c.branches(id)
	default:
		b, value, err := w.c.decide(n, w.vars(), w.judge)
		if err != nil {
			at.Error = err.Error()
			w.visit(at)
			if w.fail != nil {
				w.fail(id, err)
			}
			return false
		}
		next[0] = b
		at.Branch, at.Value = b, value
		w.visit(at)
	}
	for _, b := range next {
		if w.follow(id, b) {
			found = true
			if w.act == nil {
				return true
			}
		}
	}
	return found
}

func (w *walker) vars() map[string]any {
	env := w.env()
	env["loop"] = w.loops
	return env
}

func (w *walker) run(starts []string) (found bool) {
	for _, start := range starts {
		w.visit(Visit{Node: start})
		if w.follow(start, "") {
			found = true
			if w.act == nil {
				return true
			}
		}
	}
	for len(w.jumps) > 0 {
		j := w.jumps[0]
		w.jumps = w.jumps[1:]
		if w.loops >= MaxLoops {
			if w.fail != nil {
				w.fail(j.wire.To, ErrLoops)
			}
			return found
		}
		w.loops++
		w.forget(j.wire.To)
		for _, id := range j.path {
			w.seen[id] = true
		}
		w.seen[j.wire.To] = true
		w.path = j.path
		w.enter(j.wire)
	}
	return found
}

func (w *walker) forget(id string) {
	todo := []string{id}
	gone := map[string]bool{id: true}
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		delete(w.seen, at)
		for _, e := range w.c.next[at] {
			if !gone[e.To] {
				gone[e.To] = true
				todo = append(todo, e.To)
			}
		}
	}
}

func (c *compiledGraph) starts(ev *event.Event) []string {
	if len(c.triggers) == 0 {
		return []string{TriggerNode}
	}
	var ids []string
	for _, t := range c.triggers {
		if !inScope(t.Sources, t.Types, ev) {
			continue
		}
		if ask := c.asks[t.ID]; ask == "" || contains(ev.Triggers, ask) {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

func (c *compiledGraph) reaches(ev *event.Event) (bool, error) {
	env := Env(ev, nil)
	var first error
	w := &walker{c: c, env: func() map[string]any { return env }, seen: map[string]bool{},
		fail: func(id string, err error) {
			if first == nil {
				first = fmt.Errorf("条件 %s: %w", id, err)
			}
		}}
	return w.run(c.starts(ev)), first
}

func (c *Compiled) Walk(ev *event.Event, outputs map[string]any, act func(Step, map[string]any) bool, fail func(id string, err error), judge Judge, note func(Visit)) {
	if c.graph == nil {
		return
	}
	c.walker(ev, outputs, act, fail, judge, note).run(c.graph.starts(ev))
}

func (c *Compiled) WalkFrom(node string, ev *event.Event, outputs map[string]any, act func(Step, map[string]any) bool, fail func(id string, err error), judge Judge, note func(Visit)) bool {
	if c.graph == nil || c.graph.nodes[node] == nil {
		return false
	}
	w := c.walker(ev, outputs, act, fail, judge, note)
	w.seen[node] = true
	w.run([]string{node})
	return true
}

func (c *Compiled) walker(ev *event.Event, outputs map[string]any, act func(Step, map[string]any) bool, fail func(id string, err error), judge Judge, note func(Visit)) *walker {
	return &walker{c: c.graph, env: func() map[string]any { return Env(ev, outputs) }, seen: map[string]bool{},
		act: act, fail: fail, judge: judge, note: note}
}
