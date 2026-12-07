package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dounx/cat/plugins/internal/watchlist"
	cat "github.com/dounx/cat/sdk/go"
)

var (
	now  = time.Now
	tick = 20 * time.Second
)

const grace = 90 * time.Second

var weekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

type entry struct {
	Line string
	When string
	Text string
	spec spec

	loc     *time.Location
	catchUp bool
	key     string

	cursor time.Time
}

type scheduler struct {
	entries watchlist.List[*entry]

	mu sync.Mutex
}

type firing struct {
	e      *entry
	at     time.Time
	missed bool
	manual bool
}

func parseSchedules(params map[string]any) ([]*entry, error) {
	loc, err := location(params)
	if err != nil {
		return nil, err
	}
	catchUp, _ := params["catch_up"].(bool)
	how := ""
	if loc != time.Local {
		how = "\x00" + loc.String()
	}
	text, _ := params["schedules"].(string)
	var out []*entry
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		s, used, err := parseWhen(fields)
		if err != nil {
			return nil, fmt.Errorf("看不懂的定时「%s」：%v", strings.TrimSpace(line), err)
		}
		rest := line
		for range used {
			rest = strings.TrimLeft(rest, " \t")
			rest = rest[strings.IndexAny(rest+" ", " \t"):]
		}
		e := &entry{When: strings.Join(fields[:used], " "), Text: strings.TrimSpace(rest), spec: s, loc: loc, catchUp: catchUp}
		e.Line = strings.TrimSpace(e.When + " " + e.Text)
		if e.key = e.Line + how; catchUp {
			e.key += "\x00catch-up"
		}
		if s.next(now(), loc).IsZero() {
			return nil, fmt.Errorf("定时「%s」永远不会触发", e.When)
		}
		if seen[e.Line] {
			continue
		}
		seen[e.Line] = true
		out = append(out, e)
	}
	return out, nil
}

func entryList() watchlist.List[*entry] {
	return watchlist.List[*entry]{Field: "schedules", Parse: parseSchedules, Key: func(e *entry) string { return e.key }}
}

func location(cfg map[string]any) (*time.Location, error) {
	tz, _ := cfg["timezone"].(string)
	if tz = strings.TrimSpace(tz); tz == "" {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("不认识的时区「%s」：应填 Asia/Shanghai 这样的名字", tz)
	}
	return loc, nil
}

func newScheduler(cfg map[string]any) (*scheduler, error) {
	s := &scheduler{entries: entryList()}
	return s, s.entries.Init(cfg)
}

func stateKey(line string) string { return "last:" + hash(line) }

func (e *entry) state() string {
	if e.loc != time.Local {
		return stateKey(e.Line + "\x00" + e.loc.String())
	}
	return stateKey(e.Line)
}

func hash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func (s *scheduler) resume(h *cat.Host, entries []*entry, fresh bool) {
	t := now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range entries {
		e.cursor = t
		if !e.catchUp {
			continue
		}
		raw, _ := h.StateGet(e.state())
		if last, err := time.Parse(time.RFC3339, raw); err == nil && last.Before(t) && !fresh {
			e.cursor = last
		} else {
			s.save(h, e)
		}
	}
}

func (s *scheduler) save(h *cat.Host, e *entry) {
	if err := h.StateSet(e.state(), e.cursor.Format(time.RFC3339)); err != nil {
		h.Log("error", "%s：保存状态失败：%v", e.Line, err)
	}
}

func (s *scheduler) step(t time.Time) []firing {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []firing
	for _, e := range s.entries.Items() {
		if e.cursor.IsZero() {
			continue
		}
		due := e.spec.next(e.cursor, e.loc)
		if due.IsZero() || due.After(t) {
			continue
		}
		for range 100000 {
			n := e.spec.next(due, e.loc)
			if n.IsZero() || n.After(t) {
				break
			}
			due = n
		}
		e.cursor = t
		out = append(out, firing{e: e, at: due, missed: t.Sub(due) > grace})
	}
	return out
}

func (s *scheduler) soonest() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first time.Time
	for _, e := range s.entries.Items() {
		if e.cursor.IsZero() {
			continue
		}
		if n := e.spec.next(e.cursor, e.loc); !n.IsZero() && (first.IsZero() || n.Before(first)) {
			first = n.In(e.loc)
		}
	}
	return first
}

func (s *scheduler) event(f firing) cat.Event {
	at := f.at.In(f.e.loc)
	name := f.e.Text
	if name == "" {
		name = f.e.When
	}
	if r := []rune(name); len(r) > 40 {
		name = string(r[:40]) + "…"
	}
	return cat.Event{
		Type:         "schedule.fired",
		Conversation: &cat.Conversation{ID: f.e.Line, Kind: "channel", Name: name},
		Triggers:     s.entries.AskedBy(f.e.key),
		Payload: map[string]any{
			"message_id": fmt.Sprintf("%s-%d", hash(f.e.Line), at.Unix()),
			"text":       f.e.Text,
			"schedule":   f.e.When,
			"scheduled":  at.Format(time.RFC3339),
			"date":       at.Format("2006-01-02"),
			"time":       at.Format("15:04"),
			"weekday":    weekdays[at.Weekday()],
			"missed":     f.missed,
			"manual":     f.manual,
		},
	}
}

func (s *scheduler) fire(h *cat.Host, f firing) error {
	if f.missed && !f.e.catchUp {
		h.Log("info", "「%s」错过了 %s 的触发，已跳过", f.e.Line, f.at.In(f.e.loc).Format("01-02 15:04"))
		return nil
	}
	if _, err := h.Emit(s.event(f)); err != nil {
		h.Log("error", "「%s」发出事件失败：%v", f.e.Line, err)
		return err
	}
	if f.missed {
		h.Log("info", "「%s」错过了 %s 的触发，已补发", f.e.Line, f.at.In(f.e.loc).Format("01-02 15:04"))
	}
	return nil
}

func (s *scheduler) run(ctx context.Context, h *cat.Host) {
	for {
		for _, f := range s.step(now()) {
			if f.e.catchUp {
				s.save(h, f.e)
			}
			_ = s.fire(h, f)
		}
		wait := tick
		if n := s.soonest(); !n.IsZero() {
			wait = min(wait, max(n.Sub(now()), 20*time.Millisecond))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (s *scheduler) describe(h *cat.Host) {
	n := len(s.entries.Items())
	if n == 0 {
		h.Log("info", "还没有定时：在规则的触发节点里选「定时触发」后填写")
		return
	}
	h.Log("info", "%d 个定时，下一次触发：%s", n, s.soonest().Format("2006-01-02 15:04 MST"))
}

func New() cat.Plugin {
	var (
		mu sync.Mutex
		s  *scheduler
	)
	return cat.Plugin{
		Start: func(ctx context.Context, h *cat.Host) error {
			ns, err := newScheduler(h.Config)
			if err != nil {
				return err
			}
			mu.Lock()
			s = ns
			ns.entries.Ask(h.Triggers())
			ns.resume(h, ns.entries.Items(), false)
			mu.Unlock()
			ns.describe(h)
			go ns.run(ctx, h)
			return nil
		},
		Triggers: func(_ context.Context, h *cat.Host, list []cat.Trigger) map[string]string {
			mu.Lock()
			defer mu.Unlock()
			if s == nil {
				probe := entryList()
				if probe.Init(h.Config) != nil {
					return nil
				}
				return probe.Check(list)
			}
			before := len(s.entries.Items())
			added, errs := s.entries.Ask(list)
			s.resume(h, added, true)
			if len(added) > 0 || len(s.entries.Items()) != before {
				s.describe(h)
			}
			return errs
		},
		Actions: map[string]cat.ActionFunc{
			"fire": func(_ context.Context, h *cat.Host, p map[string]any, _ cat.ActionContext) (any, error) {
				mu.Lock()
				s := s
				mu.Unlock()
				if s == nil {
					return nil, errors.New("实例尚未启动")
				}
				entries := s.entries.Items()
				if want, _ := p["schedule"].(string); strings.TrimSpace(want) != "" {
					want = strings.Join(strings.Fields(want), " ")
					all := entries
					entries = nil
					for _, e := range all {
						if want == e.Line || want == e.When || want == e.Text || want == strings.Join(strings.Fields(e.Line), " ") {
							entries = append(entries, e)
						}
					}
					if entries == nil {
						return nil, fmt.Errorf("没有这个定时：%s", want)
					}
				}
				fired := 0
				var last error
				for _, e := range entries {
					if err := s.fire(h, firing{e: e, at: now(), manual: true}); err != nil {
						last = err
						continue
					}
					fired++
				}
				return map[string]any{"fired": fired}, last
			},
		},
	}
}
