package poller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	cat "github.com/dounx/cat/sdk/go"
)

const parallel = 4

type Item interface {
	comparable
	Label() string
	Interval() time.Duration
}

type Words struct {
	Failed    string
	AllFailed string
}

type Poller[T Item] struct {
	items func() []T
	check func(context.Context, *cat.Host, T) (int, error)
	words Words
	wake  chan struct{}

	mu     sync.Mutex
	failed map[T]string
}

func New[T Item](items func() []T, check func(context.Context, *cat.Host, T) (int, error), words Words) *Poller[T] {
	return &Poller[T]{items: items, check: check, words: words, wake: make(chan struct{}, 1), failed: map[T]string{}}
}

type Result struct {
	Checked int
	Emitted int
	Errors  []string
}

func (r Result) Output(emitted string) (map[string]any, error) {
	errs := r.Errors
	if errs == nil {
		errs = []string{}
	}
	out := map[string]any{"checked": r.Checked, emitted: r.Emitted, "failed": len(errs), "errors": errs}
	if r.Checked > 0 && len(errs) == r.Checked {
		return out, errors.New(strings.Join(errs, "；"))
	}
	return out, nil
}

func (p *Poller[T]) Round(ctx context.Context, h *cat.Host, items []T) Result {
	errs := make([]string, len(items))
	counts := make([]int, len(items))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, it := range items {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			n, err := p.check(ctx, h, it)
			counts[i] = n
			if ctx.Err() != nil {
				return
			}
			msg := ""
			if err != nil {
				msg = err.Error()
				errs[i] = it.Label() + "：" + msg
			}
			p.mu.Lock()
			flipped := msg != p.failed[it]
			if msg != "" {
				p.failed[it] = msg
			} else {
				delete(p.failed, it)
			}
			p.mu.Unlock()
			if flipped && msg != "" {
				h.Log("warn", "%s %s：%s", it.Label(), p.words.Failed, msg)
			} else if flipped {
				h.Log("info", "%s 已恢复", it.Label())
			}
		}()
	}
	wg.Wait()
	res := Result{Checked: len(items)}
	for i := range items {
		res.Emitted += counts[i]
		if errs[i] != "" {
			res.Errors = append(res.Errors, errs[i])
		}
	}
	return res
}

func (p *Poller[T]) status(items []T) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	watched := make(map[T]bool, len(items))
	first, failing := "", 0
	for _, it := range items {
		watched[it] = true
		if msg := p.failed[it]; msg != "" {
			if failing++; first == "" {
				first = p.words.AllFailed + "，将继续重试：" + it.Label() + "：" + msg
			}
		}
	}
	for it := range p.failed {
		if !watched[it] {
			delete(p.failed, it)
		}
	}
	if failing < len(items) {
		return ""
	}
	return first
}

func (p *Poller[T]) Run(ctx context.Context, h *cat.Host) {
	status := ""
	last := map[T]time.Time{}
	for {
		items := p.items()
		now := time.Now()
		var due []T
		seen := make(map[T]time.Time, len(items))
		for _, it := range items {
			if t, ok := last[it]; ok && now.Sub(t) < it.Interval() {
				seen[it] = t
				continue
			}
			seen[it] = now
			due = append(due, it)
		}
		last = seen
		if len(due) > 0 {
			p.Round(ctx, h, due)
		}
		if ctx.Err() != nil {
			return
		}
		if next := p.status(items); next != status {
			if next != "" {
				h.SetStatus("error", next)
			} else {
				h.SetStatus("running", "")
			}
			status = next
		}
		wait := time.Hour
		for _, it := range items {
			wait = min(wait, time.Until(last[it].Add(it.Interval())))
		}
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		case <-time.After(max(wait, time.Second)):
		}
	}
}

func (p *Poller[T]) Wake() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}
