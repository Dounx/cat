package cat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/dounx/cat/sdk/go/jsonrpc"
)

type ActionFunc func(ctx context.Context, h *Host, params map[string]any, actx ActionContext) (any, error)

type Plugin struct {
	Start    func(ctx context.Context, h *Host) error
	Stop     func()
	Actions  map[string]ActionFunc
	Ingress  func(ctx context.Context, h *Host, req IngressRequest) (IngressResponse, error)
	Setup    func(ctx context.Context, s *Setup) (map[string]any, error)
	Options  func(ctx context.Context, h *Host, action, field string) ([]Option, error)
	Triggers func(ctx context.Context, h *Host, list []Trigger) map[string]string
}

type Option struct {
	Value string `json:"value"`
	Title string `json:"title,omitempty"`
	Note  string `json:"note,omitempty"`
}

type Host struct {
	conn       *jsonrpc.Conn
	Config     map[string]any
	InstanceID string
	DataDir    string
	BlobsDir   string

	mu       sync.Mutex
	triggers []Trigger
}

func (h *Host) Triggers() []Trigger {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.triggers
}

func (h *Host) Emit(ev Event) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := h.conn.Call(context.Background(), "event.emit", ev, &out)
	return out.ID, err
}

func (h *Host) Log(level, format string, args ...any) {
	_ = h.conn.Notify("log", map[string]string{"level": level, "message": fmt.Sprintf(format, args...)})
}

func (h *Host) SetStatus(status, message string) {
	_ = h.conn.Notify("status", map[string]string{"status": status, "message": message})
}

func (h *Host) StateGet(key string) (string, bool) {
	var out struct {
		Value string `json:"value"`
		Found bool   `json:"found"`
	}
	if err := h.conn.Call(context.Background(), "state.get", map[string]string{"key": key}, &out); err != nil {
		return "", false
	}
	return out.Value, out.Found
}

func (h *Host) StateSet(key, value string) error {
	return h.conn.Call(context.Background(), "state.set", map[string]string{"key": key, "value": value}, nil)
}

func (h *Host) String(key string) string {
	s, _ := h.Config[key].(string)
	return s
}

func (h *Host) Dependency(ctx context.Context, name string) (string, error) {
	var out struct {
		Path string `json:"path"`
	}
	err := h.conn.Call(ctx, "host.dependency", map[string]string{"name": name}, &out)
	return out.Path, err
}

var ErrCancelled = errors.New("cancelled by user")

type Setup struct {
	*Host
	Existing map[string]any
}

func (s *Setup) Show(step Step) {
	_ = s.conn.Call(context.Background(), "setup.show", step, nil)
}

func (s *Setup) Ask(ctx context.Context, step Step) (map[string]any, error) {
	var out map[string]any
	err := s.conn.Call(ctx, "setup.ask", step, &out)
	var rpcErr *jsonrpc.Error
	if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeCancelled {
		return nil, ErrCancelled
	}
	return out, err
}

func (s *Setup) Progress(title string, fraction float64) {
	s.Show(Step{Kind: StepProgress, Title: title, Progress: fraction})
}

func (s *Setup) Confirm(ctx context.Context, title, description string) (bool, error) {
	out, err := s.Ask(ctx, Step{Kind: StepConfirm, Title: title, Description: description})
	ok, _ := out["confirmed"].(bool)
	return ok, err
}

func Run(p Plugin) {
	if err := Serve(p, os.Stdin, os.Stdout); err != nil && err != io.EOF {
		fmt.Fprintln(os.Stderr, "plugin:", err)
		os.Exit(1)
	}
}

func Serve(p Plugin, r io.Reader, w io.Writer) error {
	conn := jsonrpc.New(r, w)
	host := &Host{conn: conn}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			cancel()
			if p.Stop != nil {
				p.Stop()
			}
		})
	}

	conn.Handle("initialize", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in struct {
			Instance struct {
				ID string `json:"id"`
			} `json:"instance"`
			Config   map[string]any `json:"config"`
			DataDir  string         `json:"data_dir"`
			BlobsDir string         `json:"blobs_dir"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		host.Config, host.InstanceID, host.DataDir, host.BlobsDir = in.Config, in.Instance.ID, in.DataDir, in.BlobsDir
		if host.BlobsDir == "" && host.DataDir != "" {
			host.BlobsDir = filepath.Join(host.DataDir, "blobs")
		}
		if host.Config == nil {
			host.Config = map[string]any{}
		}
		return map[string]any{"protocol": ProtocolVersion}, nil
	})
	conn.Handle("start", func(context.Context, json.RawMessage) (any, error) {
		if p.Start == nil {
			return nil, nil
		}
		return nil, p.Start(ctx, host)
	})
	conn.Handle("stop", func(context.Context, json.RawMessage) (any, error) {
		stop()
		return nil, nil
	})
	conn.Handle("action.invoke", func(rctx context.Context, raw json.RawMessage) (any, error) {
		var in struct {
			Action  string         `json:"action"`
			Params  map[string]any `json:"params"`
			Context ActionContext  `json:"context"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		fn := p.Actions[in.Action]
		if fn == nil {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: "unknown action: " + in.Action}
		}
		if in.Params == nil {
			in.Params = map[string]any{}
		}
		in.Context.conn = conn
		return fn(rctx, host, in.Params, in.Context)
	})
	conn.Handle("triggers.set", func(_ context.Context, raw json.RawMessage) (any, error) {
		var in struct {
			Triggers []Trigger `json:"triggers"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		host.mu.Lock()
		host.triggers = in.Triggers
		host.mu.Unlock()
		errs := map[string]string{}
		if p.Triggers != nil {
			for id, msg := range p.Triggers(ctx, host, in.Triggers) {
				errs[id] = msg
			}
		}
		return map[string]any{"errors": errs}, nil
	})
	conn.Handle("options.list", func(rctx context.Context, raw json.RawMessage) (any, error) {
		var in struct {
			Action string `json:"action"`
			Field  string `json:"field"`
		}
		_ = json.Unmarshal(raw, &in)
		opts := []Option{}
		if p.Options != nil {
			found, err := p.Options(rctx, host, in.Action, in.Field)
			if err != nil {
				return nil, err
			}
			opts = append(opts, found...)
		}
		return map[string]any{"options": opts}, nil
	})
	conn.Handle("ingress.request", func(rctx context.Context, raw json.RawMessage) (any, error) {
		if p.Ingress == nil {
			return IngressResponse{Status: 404}, nil
		}
		var req IngressRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		return p.Ingress(rctx, host, req)
	})
	conn.Handle("setup.run", func(rctx context.Context, raw json.RawMessage) (any, error) {
		if p.Setup == nil {
			return nil, errors.New("this plugin has no setup wizard")
		}
		var in struct {
			Existing map[string]any `json:"existing"`
		}
		_ = json.Unmarshal(raw, &in)
		if in.Existing == nil {
			in.Existing = map[string]any{}
		}
		cfg, err := p.Setup(rctx, &Setup{Host: host, Existing: in.Existing})
		if errors.Is(err, ErrCancelled) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeCancelled, Message: "cancelled"}
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"config": cfg}, nil
	})

	err := conn.Serve()
	stop()
	return err
}
