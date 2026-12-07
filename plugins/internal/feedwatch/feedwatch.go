package feedwatch

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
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
	defaultHub      = "https://rsshub.app"
	defaultInterval = 10
	maxBody         = 16 << 20
	maxSeen         = 2000
	summaryRunes    = 500
	userAgent       = "Cat-RSS/0.1 (+https://github.com/dounx/cat)"
)

type sub struct {
	Spec string
	URL  string
	Hub  bool

	every    atomic.Int64
	existing atomic.Bool

	mu sync.Mutex
}

func (s *sub) Label() string           { return s.Spec }
func (s *sub) Interval() time.Duration { return time.Duration(s.every.Load()) }

type subState struct {
	Seen     []string `json:"seen"`
	ETag     string   `json:"etag,omitempty"`
	Modified string   `json:"modified,omitempty"`
}

type watcher struct {
	kind   Kind
	hub    string
	secret string
	client *http.Client
	subs   watchlist.List[*sub]
	poll   *poller.Poller[*sub]
}

func isURL(s string) bool {
	s = strings.ToLower(s)
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func route(s string) (string, bool) {
	if strings.HasPrefix(strings.ToLower(s), "rsshub://") {
		return "/" + strings.TrimLeft(s[len("rsshub://"):], "/"), true
	}
	return s, strings.HasPrefix(s, "/")
}

func parseSpec(kind Kind, line string) (string, error) {
	spec, isRoute := route(line)
	if kind == RSSHub {
		switch {
		case isURL(line):
			return "", fmt.Errorf("「%s」是完整地址，不是路由：普通 RSS / Atom 源请用 RSS 插件订阅", line)
		case !isRoute:
			return "", fmt.Errorf("看不懂的路由「%s」：路由以 / 开头，如 /github/issue/DIYgod/RSSHub", line)
		}
		if _, err := url.Parse("http://hub" + spec); err != nil {
			return "", fmt.Errorf("路由无效：%s", line)
		}
		return spec, nil
	}
	switch {
	case isRoute:
		return "", fmt.Errorf("「%s」是 RSSHub 路由，请用 RSSHub 插件订阅", line)
	case !isURL(line):
		return "", fmt.Errorf("看不懂的订阅源「%s」：请填完整的 http(s) 地址", line)
	}
	if u, err := url.Parse(line); err != nil || u.Host == "" {
		return "", fmt.Errorf("地址无效：%s", line)
	}
	return line, nil
}

func parseSpecs(kind Kind, text string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		spec, err := parseSpec(kind, line)
		if err != nil {
			return nil, err
		}
		if !seen[spec] {
			seen[spec] = true
			out = append(out, spec)
		}
	}
	return out, nil
}

func (k Kind) field() string {
	if k == RSSHub {
		return "routes"
	}
	return "feeds"
}

func (k Kind) noun() string {
	if k == RSSHub {
		return "路由"
	}
	return "订阅源"
}

func pace(params map[string]any) (every time.Duration, existing bool) {
	minutes := float64(defaultInterval)
	switch v := params["interval"].(type) {
	case float64:
		minutes = v
	case string:
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			minutes = n
		}
	}
	return time.Duration(max(minutes, 1) * float64(time.Minute)), params["emit_existing"] == true
}

func (w *watcher) parse(params map[string]any) ([]*sub, error) {
	text, _ := params[w.kind.field()].(string)
	specs, err := parseSpecs(w.kind, text)
	if err != nil {
		return nil, err
	}
	every, existing := pace(params)
	subs := make([]*sub, len(specs))
	for i, spec := range specs {
		subs[i] = w.newSub(spec)
		subs[i].every.Store(int64(every))
		subs[i].existing.Store(existing)
	}
	return subs, nil
}

func (w *watcher) list() watchlist.List[*sub] {
	return watchlist.List[*sub]{
		Field: w.kind.field(), Parse: w.parse, Key: func(s *sub) string { return s.Spec },
		Merge: func(kept *sub, wanted []*sub) {
			every, existing := wanted[0].Interval(), false
			for _, s := range wanted {
				every = min(every, s.Interval())
				existing = existing || s.existing.Load()
			}
			kept.every.Store(int64(every))
			kept.existing.Store(existing)
		},
	}
}

func newWatcher(kind Kind, cfg map[string]any) (*watcher, error) {
	str := func(k string) string { s, _ := cfg[k].(string); return strings.TrimSpace(s) }
	w := &watcher{kind: kind, client: &http.Client{Timeout: 30 * time.Second}}
	if kind == RSSHub {
		w.secret = str("access_key")
		w.hub = strings.TrimRight(str("base_url"), "/")
		if w.hub == "" {
			w.hub = defaultHub
		}
		if u, err := url.Parse(w.hub); err != nil || !isURL(w.hub) || u.Host == "" {
			return nil, errors.New("RSSHub 实例地址无效，应以 http:// 或 https:// 开头")
		}
	}
	w.subs = w.list()
	w.poll = poller.New(w.subs.Items, w.check, poller.Words{Failed: "获取失败", AllFailed: "全部获取失败"})
	return w, w.subs.Init(cfg)
}

func (w *watcher) newSub(spec string) *sub {
	if w.kind != RSSHub {
		return &sub{Spec: spec, URL: spec}
	}
	s := &sub{Spec: spec, URL: w.hub + spec, Hub: true}
	if u, err := url.Parse(s.URL); err == nil && w.secret != "" {
		q := u.Query()
		q.Set("key", w.secret)
		u.RawQuery = q.Encode()
		s.URL = u.String()
	}
	return s
}

func stateKey(spec string) string { return "feed:" + hash(spec) }

func hash(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func itemKey(it item) string {
	switch {
	case it.ID != "":
		return hash(it.ID)
	case it.Link != "":
		return hash(it.Link)
	}
	return hash(it.Title + "\x00" + it.RawDate)
}

func (w *watcher) scrub(err error) error {
	if err == nil || w.secret == "" {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), url.QueryEscape(w.secret), "<key>")
	return errors.New(strings.ReplaceAll(msg, w.secret, "<key>"))
}

func (w *watcher) fetch(ctx context.Context, s *sub, st *subState) (*feed, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/rss+xml, application/atom+xml, application/xml;q=0.9, text/xml;q=0.9, */*;q=0.5")
	if st.ETag != "" {
		req.Header.Set("If-None-Match", st.ETag)
	}
	if st.Modified != "" {
		req.Header.Set("If-Modified-Since", st.Modified)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		page, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		reason := ""
		if s.Hub {
			reason = hubError(page)
		}
		hint := ""
		switch {
		case s.Hub && (resp.StatusCode == 401 || resp.StatusCode == 403 || strings.Contains(reason, "Authentication failed")):
			hint = "（RSSHub 拒绝访问：检查访问密钥，或换一个实例）"
		case s.Hub && (resp.StatusCode == 404 || strings.Contains(reason, "NotFoundError")):
			hint = "（路由不存在，或这个实例没有启用它）"
		case reason != "":
			hint = "（RSSHub：" + reason + "）"
		case resp.StatusCode == 429 || resp.StatusCode == 503:
			hint = "（被限流或暂时不可用）"
		}
		return nil, fmt.Errorf("HTTP %d%s", resp.StatusCode, hint)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBody {
		return nil, errors.New("订阅源内容过大")
	}
	f, err := parseFeed(body, resp.Request.URL.String())
	if err != nil {
		return nil, err
	}
	st.ETag, st.Modified = resp.Header.Get("ETag"), resp.Header.Get("Last-Modified")
	return f, nil
}

func hubError(page []byte) string {
	text := html.UnescapeString(oneLine(reTag.ReplaceAllString(string(page), " ")))
	m := reHubError.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	return truncate(m[1], 200)
}

var reHubError = regexp.MustCompile(`Error Message:\s*(.+?)\s+Route:`)

func (w *watcher) check(ctx context.Context, h *cat.Host, s *sub) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var st subState
	raw, known := h.StateGet(stateKey(s.Spec))
	if known && json.Unmarshal([]byte(raw), &st) != nil {
		st, known = subState{}, false
	}
	f, err := w.fetch(ctx, s, &st)
	if err != nil {
		return 0, w.scrub(err)
	}
	if f == nil {
		return 0, nil
	}

	old := make(map[string]bool, len(st.Seen))
	for _, k := range st.Seen {
		old[k] = true
	}
	announce := known || s.existing.Load()
	current := make([]string, 0, len(f.Items))
	inDoc := map[string]bool{}
	var fresh []item
	for _, it := range f.Items {
		k := itemKey(it)
		if inDoc[k] {
			continue
		}
		inDoc[k] = true
		current = append(current, k)
		if !old[k] && announce {
			fresh = append(fresh, it)
		}
	}

	emitted, failed := 0, map[string]bool{}
	for i := len(fresh) - 1; i >= 0; i-- {
		if _, err := h.Emit(w.event(s, f, fresh[i])); err != nil {
			h.Log("error", "%s：发出事件失败：%v", s.Spec, err)
			failed[itemKey(fresh[i])] = true
			continue
		}
		emitted++
	}

	seen := make([]string, 0, len(current)+len(st.Seen))
	for _, k := range current {
		if !failed[k] {
			seen = append(seen, k)
		}
	}
	for _, k := range st.Seen {
		if !inDoc[k] {
			seen = append(seen, k)
		}
	}
	if len(seen) > maxSeen && len(seen) > 2*len(current) {
		seen = seen[:max(maxSeen, 2*len(current))]
	}
	st.Seen = seen
	if len(failed) > 0 {
		st.ETag, st.Modified = "", ""
	}
	if data, err := json.Marshal(st); err == nil {
		if err := h.StateSet(stateKey(s.Spec), string(data)); err != nil {
			h.Log("error", "%s：保存状态失败：%v", s.Spec, err)
		}
	}
	if !known {
		h.Log("info", "已订阅 %s（%s，现有 %d 条）", s.Spec, f.Title, len(current))
	}
	return emitted, nil
}

func (w *watcher) event(s *sub, f *feed, it item) cat.Event {
	content := htmlToText(it.HTML)
	summary := truncate(content, summaryRunes)
	parts := make([]string, 0, 3)
	if it.Title != "" {
		parts = append(parts, it.Title)
	}
	if summary != "" && summary != it.Title {
		parts = append(parts, summary)
	}
	if it.Link != "" {
		parts = append(parts, it.Link)
	}
	id := it.ID
	if id == "" {
		id = it.Link
	}
	if id == "" {
		id = itemKey(it)
	}
	payload := map[string]any{
		"text":         strings.Join(parts, "\n\n"),
		"message_id":   id,
		"title":        it.Title,
		"link":         it.Link,
		"summary":      summary,
		"content":      content,
		"content_html": it.HTML,
		"feed":         s.Spec,
		"feed_title":   f.Title,
		"feed_link":    f.Link,
	}
	if it.Author != "" {
		payload["author"] = it.Author
	}
	if len(it.Categories) > 0 {
		payload["categories"] = it.Categories
	}
	if imgs := images(it.HTML); len(imgs) > 0 {
		payload["images"] = imgs
	}
	if len(it.Enclosures) > 0 {
		payload["enclosures"] = it.Enclosures
	}
	if !it.Published.IsZero() {
		payload["published"] = it.Published.UTC().Format(time.RFC3339)
	} else if it.RawDate != "" {
		payload["published"] = it.RawDate
	}
	name := f.Title
	if name == "" {
		name = s.Spec
	}
	ev := cat.Event{
		Type:         "feed.item",
		Conversation: &cat.Conversation{ID: s.Spec, Kind: "channel", Name: name},
		Payload:      payload,
		Triggers:     w.subs.AskedBy(s.Spec),
	}
	if it.Author != "" {
		ev.Actor = &cat.Actor{ID: it.Author, Name: it.Author}
	}
	return ev
}

type Kind int

const (
	RSS Kind = iota
	RSSHub
)

func New(kind Kind) cat.Plugin {
	var (
		mu sync.Mutex
		w  *watcher
	)
	started := func() *watcher {
		mu.Lock()
		defer mu.Unlock()
		return w
	}
	param, noun := "feed", kind.noun()
	if kind == RSSHub {
		param = "route"
	}
	return cat.Plugin{
		Start: func(ctx context.Context, h *cat.Host) error {
			nw, err := newWatcher(kind, h.Config)
			if err != nil {
				return err
			}
			mu.Lock()
			w = nw
			nw.subs.Ask(h.Triggers())
			mu.Unlock()
			if n := len(nw.subs.Items()); n > 0 {
				h.Log("info", "订阅 %d 个%s", n, noun)
			} else {
				h.Log("info", "还没有要订阅的%s：在规则的触发节点里填写", noun)
			}
			go nw.poll.Run(ctx, h)
			return nil
		},
		Triggers: func(_ context.Context, h *cat.Host, list []cat.Trigger) map[string]string {
			mu.Lock()
			defer mu.Unlock()
			if w == nil {
				probe := (&watcher{kind: kind}).list()
				_ = probe.Init(h.Config)
				return probe.Check(list)
			}
			before := len(w.subs.Items())
			added, errs := w.subs.Ask(list)
			if n := len(w.subs.Items()); len(added) > 0 || n != before {
				h.Log("info", "规则要订阅的%s有变化：现在订阅 %d 个", noun, n)
			}
			w.poll.Wake()
			return errs
		},
		Actions: map[string]cat.ActionFunc{
			"check": func(ctx context.Context, h *cat.Host, p map[string]any, _ cat.ActionContext) (any, error) {
				w := started()
				if w == nil {
					return nil, errors.New("实例尚未启动")
				}
				subs := w.subs.Items()
				if want, _ := p[param].(string); strings.TrimSpace(want) != "" {
					want = strings.TrimSpace(want)
					if kind == RSSHub {
						want, _ = route(want)
					}
					i := slices.IndexFunc(subs, func(s *sub) bool { return s.Spec == want })
					if i < 0 {
						return nil, fmt.Errorf("没有订阅这个%s：%s", noun, want)
					}
					subs = subs[i : i+1]
				}
				return w.poll.Round(ctx, h, subs).Output("new")
			},
		},
	}
}
