package cattest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	cat "github.com/dounx/cat/sdk/go"
	"github.com/dounx/cat/sdk/go/jsonrpc"
)

type Harness struct {
	t    testing.TB
	conn *jsonrpc.Conn

	Events  chan cat.Event
	Steps   chan cat.Step
	Answers chan map[string]any

	mu       sync.Mutex
	state    map[string]string
	statuses []string
	progress map[string]func(map[string]any)
	callSeq  uint64
}

type Options struct {
	Config   map[string]any
	DataDir  string
	BlobsDir string
	State    map[string]string
}

func New(t testing.TB, p cat.Plugin, opts Options) *Harness {
	t.Helper()
	hostR, pluginW := io.Pipe()
	pluginR, hostW := io.Pipe()
	h := &Harness{
		t: t, conn: jsonrpc.New(hostR, hostW),
		Events: make(chan cat.Event, 256), Steps: make(chan cat.Step, 256), Answers: make(chan map[string]any, 16),
		state:    map[string]string{},
		progress: map[string]func(map[string]any){},
	}
	for k, v := range opts.State {
		h.state[k] = v
	}
	n := 0
	h.conn.Handle("event.emit", func(_ context.Context, raw json.RawMessage) (any, error) {
		var ev cat.Event
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, err
		}
		h.mu.Lock()
		n++
		id := "ev" + string(rune('0'+n%10))
		h.mu.Unlock()
		h.Events <- ev
		return map[string]string{"id": id}, nil
	})
	h.conn.Handle("log", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in struct{ Level, Message string }
		_ = json.Unmarshal(raw, &in)
		t.Logf("[plugin %s] %s", in.Level, in.Message)
		return nil, nil
	})
	h.conn.Handle("status", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in struct{ Status, Message string }
		_ = json.Unmarshal(raw, &in)
		h.mu.Lock()
		h.statuses = append(h.statuses, in.Status)
		h.mu.Unlock()
		return nil, nil
	})
	h.conn.Handle("state.get", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in struct{ Key string }
		_ = json.Unmarshal(raw, &in)
		h.mu.Lock()
		defer h.mu.Unlock()
		v, ok := h.state[in.Key]
		return map[string]any{"value": v, "found": ok}, nil
	})
	h.conn.Handle("state.set", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in struct{ Key, Value string }
		_ = json.Unmarshal(raw, &in)
		h.mu.Lock()
		defer h.mu.Unlock()
		h.state[in.Key] = in.Value
		return nil, nil
	})
	h.conn.Handle("action.progress", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in map[string]any
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, nil
		}
		callID, _ := in["call_id"].(string)
		if callID == "" {
			return nil, nil
		}
		h.mu.Lock()
		fn := h.progress[callID]
		h.mu.Unlock()
		if fn != nil {
			delete(in, "call_id")
			fn(in)
		}
		return nil, nil
	})
	h.conn.Handle("setup.show", func(_ context.Context, raw json.RawMessage) (any, error) {
		var s cat.Step
		_ = json.Unmarshal(raw, &s)
		h.Steps <- s
		return nil, nil
	})
	h.conn.Handle("setup.ask", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var s cat.Step
		_ = json.Unmarshal(raw, &s)
		h.Steps <- s
		select {
		case ans := <-h.Answers:
			if ans == nil {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeCancelled, Message: "cancelled"}
			}
			return ans, nil
		case <-time.After(10 * time.Second):
			return nil, errors.New("cattest: no answer queued for step " + s.Title)
		}
	})
	go func() { _ = h.conn.Serve() }()
	go func() { _ = cat.Serve(p, pluginR, pluginW) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = h.conn.Call(ctx, "stop", nil, nil)
		cancel()
		hostW.Close()
		pluginW.Close()
	})
	if opts.DataDir == "" {
		opts.DataDir = t.TempDir()
	}
	if opts.BlobsDir == "" {
		opts.BlobsDir = filepath.Join(opts.DataDir, "blobs")
	}
	if opts.Config == nil {
		opts.Config = map[string]any{}
	}
	err := h.call("initialize", map[string]any{
		"protocol": cat.ProtocolVersion, "instance": map[string]string{"id": "test-instance"},
		"config": opts.Config, "data_dir": opts.DataDir, "blobs_dir": opts.BlobsDir,
	}, nil)
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	return h
}

func (h *Harness) call(method string, params, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return h.conn.Call(ctx, method, params, out)
}

func (h *Harness) Start() error { return h.call("start", nil, nil) }

func (h *Harness) Invoke(action string, params map[string]any, trigger *cat.Event) (map[string]any, error) {
	return h.InvokeWithProgress(action, params, trigger, nil)
}

func (h *Harness) InvokeWithProgress(action string, params map[string]any, trigger *cat.Event, onProgress func(map[string]any)) (map[string]any, error) {
	actx := cat.ActionContext{Event: trigger}
	if onProgress != nil {
		h.mu.Lock()
		h.callSeq++
		callID := fmt.Sprintf("t%d", h.callSeq)
		h.progress[callID] = onProgress
		h.mu.Unlock()
		actx.CallID = callID
		defer func() {
			h.mu.Lock()
			delete(h.progress, callID)
			h.mu.Unlock()
		}()
	}
	var out map[string]any
	err := h.call("action.invoke", map[string]any{"action": action, "params": params, "context": actx}, &out)
	return out, err
}

func (h *Harness) SetTriggers(list ...cat.Trigger) (map[string]string, error) {
	if list == nil {
		list = []cat.Trigger{}
	}
	var out struct {
		Errors map[string]string `json:"errors"`
	}
	err := h.call("triggers.set", map[string]any{"triggers": list}, &out)
	return out.Errors, err
}

func (h *Harness) Options(action, field string) ([]cat.Option, error) {
	var out struct {
		Options []cat.Option `json:"options"`
	}
	err := h.call("options.list", map[string]string{"action": action, "field": field}, &out)
	return out.Options, err
}

func (h *Harness) Ingress(req cat.IngressRequest) (cat.IngressResponse, error) {
	var out cat.IngressResponse
	err := h.call("ingress.request", req, &out)
	return out, err
}

func (h *Harness) RunSetup(existing map[string]any) (map[string]any, error) {
	var out struct {
		Config map[string]any `json:"config"`
	}
	err := h.call("setup.run", map[string]any{"existing": existing}, &out)
	return out.Config, err
}

func (h *Harness) NextEvent() cat.Event {
	h.t.Helper()
	select {
	case ev := <-h.Events:
		return ev
	case <-time.After(10 * time.Second):
		h.t.Fatal("cattest: no event emitted")
		return cat.Event{}
	}
}

func (h *Harness) State(key string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.state[key]
}
