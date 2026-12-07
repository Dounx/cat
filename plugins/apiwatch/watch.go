package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dounx/cat/plugins/internal/poller"
	"github.com/dounx/cat/plugins/internal/watchlist"
	cat "github.com/dounx/cat/sdk/go"
)

const (
	defaultInterval = 10
	maxBody         = 8 << 20
	maxKeep         = 256 << 10
	changesShown    = 10
	lineRunes       = 200
	userAgent       = "Cat-APIWatch/0.1 (+https://github.com/dounx/cat)"
)

var methods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

type api struct {
	Spec   string
	Name   string
	Method string
	URL    string
	Path   string
	path   []string

	headers http.Header
	body    string
	ignore  [][]string
	rules   string
	key     string
	every   atomic.Int64

	mu sync.Mutex
}

type apiState struct {
	Hash     string `json:"hash"`
	Value    string `json:"value,omitempty"`
	Rules    string `json:"rules,omitempty"`
	ETag     string `json:"etag,omitempty"`
	Modified string `json:"modified,omitempty"`
}

type watcher struct {
	apis   watchlist.List[*api]
	client *http.Client
	poll   *poller.Poller[*api]
}

func (a *api) Label() string           { return a.Name }
func (a *api) Interval() time.Duration { return time.Duration(a.every.Load()) }

func parseAPIs(params map[string]any) ([]*api, error) {
	str := func(k string) string { s, _ := params[k].(string); return strings.TrimSpace(s) }
	headers, body := http.Header{}, str("body")
	for _, line := range strings.Split(str("headers"), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if name = strings.TrimSpace(name); !ok || name == "" || strings.ContainsAny(name, " \t") {
			return nil, fmt.Errorf("请求头格式应为「名称: 值」：%s", line)
		}
		headers.Set(name, strings.TrimSpace(value))
	}
	if auth := str("auth"); auth != "" {
		headers.Set("Authorization", auth)
	}
	var ignore [][]string
	var patterns []string
	for _, line := range strings.Split(str("ignore"), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		p, err := parsePath(line, true)
		if err != nil {
			return nil, fmt.Errorf("忽略的字段：%v", err)
		}
		ignore = append(ignore, p)
		patterns = append(patterns, strings.Join(p, "\x00"))
	}
	rules := ""
	if len(patterns) > 0 {
		rules = hash(strings.Join(patterns, "\n"))
	}
	how := rules
	if len(headers) > 0 || body != "" {
		names := make([]string, 0, len(headers))
		for name := range headers {
			names = append(names, name+": "+headers.Get(name))
		}
		sort.Strings(names)
		how = hash(rules + "\x00" + strings.Join(names, "\n") + "\x00" + body)
	}
	minutes := float64(defaultInterval)
	switch v := params["interval"].(type) {
	case float64:
		minutes = v
	case string:
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			minutes = n
		}
	}
	every := time.Duration(max(minutes, 1) * float64(time.Minute))

	var out []*api
	seen := map[string]bool{}
	for _, line := range strings.Split(str("apis"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		a := &api{Method: "GET"}
		if !strings.Contains(fields[0], "://") && len(fields) > 1 {
			a.Method = strings.ToUpper(fields[0])
			if !methods[a.Method] {
				return nil, fmt.Errorf("不支持的请求方法「%s」：可用 GET、POST、PUT、PATCH、DELETE", fields[0])
			}
			fields = fields[1:]
		}
		a.URL, a.Path = fields[0], strings.Join(fields[1:], "")
		u, err := url.Parse(a.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("看不懂的接口地址「%s」：应填完整的 http(s) 地址", a.URL)
		}
		a.Spec, a.Name = a.URL, u.Host+u.EscapedPath()
		if a.Method != "GET" {
			a.Spec, a.Name = a.Method+" "+a.Spec, a.Method+" "+a.Name
		}
		if a.Path != "" {
			if a.path, err = parsePath(a.Path, false); err != nil {
				return nil, err
			}
			a.Spec, a.Name = a.Spec+" "+a.Path, a.Name+" "+a.Path
		}
		if seen[a.Spec] {
			continue
		}
		seen[a.Spec] = true
		a.headers, a.body, a.ignore, a.rules, a.key = headers, body, ignore, rules, a.Spec
		if how != "" {
			a.key += "\x00" + how
		}
		a.every.Store(int64(every))
		out = append(out, a)
	}
	return out, nil
}

func apiList() watchlist.List[*api] {
	return watchlist.List[*api]{
		Field: "apis", Parse: parseAPIs, Key: func(a *api) string { return a.key },
		Merge: func(kept *api, wanted []*api) {
			every := wanted[0].Interval()
			for _, a := range wanted[1:] {
				every = min(every, a.Interval())
			}
			kept.every.Store(int64(every))
		},
	}
}

func newWatcher(cfg map[string]any) (*watcher, error) {
	w := &watcher{apis: apiList(), client: &http.Client{Timeout: 30 * time.Second}}
	w.poll = poller.New(w.apis.Items, w.check, poller.Words{Failed: "检查失败", AllFailed: "接口全部检查失败"})
	return w, w.apis.Init(cfg)
}

func stateKey(key string) string { return "api:" + hash(key) }

func hash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func (w *watcher) fetch(ctx context.Context, a *api, st *apiState) (value any, ok bool, err error) {
	var body io.Reader
	sendBody := a.Method != "GET" && a.body != ""
	if sendBody {
		body = strings.NewReader(a.body)
	}
	req, err := http.NewRequestWithContext(ctx, a.Method, a.URL, body)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, */*;q=0.8")
	if sendBody {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, values := range a.headers {
		req.Header[name] = values
	}
	if a.Method == "GET" {
		if st.ETag != "" {
			req.Header.Set("If-None-Match", st.ETag)
		}
		if st.Modified != "" {
			req.Header.Set("If-Modified-Since", st.Modified)
		}
	}
	resp, err := w.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		hint := ""
		switch resp.StatusCode {
		case 401, 403:
			hint = "（接口拒绝访问：检查认证信息）"
		case 404, 410:
			hint = "（接口不存在）"
		case 429, 503:
			hint = "（被限流或暂时不可用）"
		}
		return nil, false, fmt.Errorf("HTTP %d%s", resp.StatusCode, hint)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, false, err
	}
	if len(raw) > maxBody {
		return nil, false, errors.New("返回内容过大")
	}
	value, isJSON := decode(raw)
	if !isJSON && a.path != nil {
		return nil, false, errors.New("返回的不是 JSON，不能使用字段路径")
	}
	for _, p := range a.ignore {
		value = drop(value, p)
	}
	if a.path != nil {
		if value, ok = lookup(value, a.path); !ok {
			return nil, false, fmt.Errorf("返回里没有字段 %s", a.Path)
		}
	}
	st.ETag, st.Modified = resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
	return value, true, nil
}

func (w *watcher) check(ctx context.Context, h *cat.Host, a *api) (changed int, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var st apiState
	raw, known := h.StateGet(stateKey(a.key))
	if known && json.Unmarshal([]byte(raw), &st) != nil {
		known = false
	}
	if known && st.Rules != a.rules {
		known = false
	}
	if !known {
		st = apiState{}
	}
	value, ok, err := w.fetch(ctx, a, &st)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	text := canonical(value)
	sum := hash(text)
	if known && sum != st.Hash {
		var old any
		haveOld := false
		if st.Value != "" {
			old, haveOld = decode([]byte(st.Value))
		}
		if _, err := h.Emit(w.event(a, value, old, haveOld, sum)); err != nil {
			return 0, fmt.Errorf("发出事件失败：%v", err)
		}
		changed = 1
	}
	st.Hash, st.Rules, st.Value = sum, a.rules, ""
	if len(text) <= maxKeep {
		st.Value = text
	}
	if data, err := json.Marshal(st); err == nil {
		if err := h.StateSet(stateKey(a.key), string(data)); err != nil {
			h.Log("error", "%s：保存状态失败：%v", a.Name, err)
		}
	}
	if !known {
		h.Log("info", "开始监控 %s", a.Name)
	}
	return changed, nil
}

func (w *watcher) event(a *api, value, old any, haveOld bool, sum string) cat.Event {
	payload := map[string]any{
		"message_id": hash(a.Spec) + "-" + sum,
		"url":        a.URL,
		"method":     a.Method,
		"path":       a.Path,
		"name":       a.Name,
		"value":      value,
		"diff":       haveOld,
	}
	parts := []string{"接口返回有变动：" + a.Name}
	if haveOld {
		changes := []change{}
		diff(a.Path, old, value, &changes)
		payload["previous"], payload["changes"] = old, changes
		var b strings.Builder
		for i, c := range changes {
			if i == changesShown {
				fmt.Fprintf(&b, "… 还有 %d 处", len(changes)-i)
				break
			}
			b.WriteString(describe(c) + "\n")
		}
		if s := strings.TrimRight(b.String(), "\n"); s != "" {
			parts = append(parts, s)
		}
	}
	payload["text"] = strings.Join(parts, "\n\n")
	return cat.Event{
		Type:         "api.changed",
		Conversation: &cat.Conversation{ID: a.Spec, Kind: "channel", Name: a.Name},
		Payload:      payload,
		Triggers:     w.apis.AskedBy(a.key),
	}
}

func describe(c change) string {
	var line string
	switch c.Type {
	case "added":
		line = "+ " + c.Path + "：" + canonical(c.New)
	case "removed":
		line = "- " + c.Path + "：" + canonical(c.Old)
	default:
		line = canonical(c.Old) + " → " + canonical(c.New)
		if c.Path != "" {
			line = c.Path + "：" + line
		}
		line = "~ " + line
	}
	if r := []rune(line); len(r) > lineRunes {
		line = string(r[:lineRunes]) + "…"
	}
	return line
}

func New() cat.Plugin {
	var (
		mu sync.Mutex
		w  *watcher
	)
	return cat.Plugin{
		Start: func(ctx context.Context, h *cat.Host) error {
			nw, err := newWatcher(h.Config)
			if err != nil {
				return err
			}
			mu.Lock()
			w = nw
			nw.apis.Ask(h.Triggers())
			mu.Unlock()
			if n := len(nw.apis.Items()); n > 0 {
				h.Log("info", "监控 %d 个接口", n)
			} else {
				h.Log("info", "还没有要监控的接口：在规则的触发节点里选「接口变动」后填写")
			}
			go nw.poll.Run(ctx, h)
			return nil
		},
		Triggers: func(_ context.Context, h *cat.Host, list []cat.Trigger) map[string]string {
			mu.Lock()
			defer mu.Unlock()
			if w == nil {
				probe := apiList()
				if probe.Init(h.Config) != nil {
					return nil
				}
				return probe.Check(list)
			}
			before := len(w.apis.Items())
			added, errs := w.apis.Ask(list)
			if n := len(w.apis.Items()); len(added) > 0 || n != before {
				h.Log("info", "规则要监控的接口有变化：现在监控 %d 个", n)
			}
			w.poll.Wake()
			return errs
		},
		Actions: map[string]cat.ActionFunc{
			"check": func(ctx context.Context, h *cat.Host, p map[string]any, _ cat.ActionContext) (any, error) {
				mu.Lock()
				w := w
				mu.Unlock()
				if w == nil {
					return nil, errors.New("实例尚未启动")
				}
				apis := w.apis.Items()
				if want, _ := p["api"].(string); strings.TrimSpace(want) != "" {
					want = strings.Join(strings.Fields(want), " ")
					all := apis
					apis = nil
					for _, a := range all {
						if a.Spec == want || a.URL == want {
							apis = append(apis, a)
						}
					}
					if apis == nil {
						return nil, fmt.Errorf("没有监控这个接口：%s", want)
					}
				}
				return w.poll.Round(ctx, h, apis).Output("changed")
			},
		},
	}
}
