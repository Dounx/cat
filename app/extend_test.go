package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dounx/cat/core/update"
)

func TestMCPInitializeReportsAppVersion(t *testing.T) {
	prevVersion := Version
	prevLogger := slog.Default()
	Version = "0.1.0"
	t.Cleanup(func() {
		Version = prevVersion
		slog.SetDefault(prevLogger)
	})

	a, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   t.TempDir(),
		MarketURL: "off",
		UpdateURL: "off",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		_ = a.listener.Close()
		_ = a.Store.Close()
	})

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`),
	)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Result struct {
			ServerInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, rec.Body.String())
	}
	if resp.Result.ServerInfo.Version != "0.1.0" {
		t.Fatalf("serverInfo.version = %q, want %q", resp.Result.ServerInfo.Version, "0.1.0")
	}
}

func TestMarketUnconfiguredReturnsCleanResponse(t *testing.T) {
	prevLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	a, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   t.TempDir(),
		UpdateURL: "off",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		_ = a.listener.Close()
		_ = a.Store.Close()
	})

	req := httptest.NewRequest(http.MethodGet, "/api/market", nil)
	rec := httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Configured bool   `json:"configured"`
		URL        string `json:"url"`
		Error      string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Configured || resp.URL != "" || resp.Error != "" {
		t.Fatalf("unexpected unconfigured market response: %+v", resp)
	}
}

func TestUpdateChannelPersistenceAndLocking(t *testing.T) {
	prevVersion := Version
	prevLogger := slog.Default()
	Version = "0.1.0"
	t.Cleanup(func() {
		Version = prevVersion
		slog.SetDefault(prevLogger)
	})

	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(update.Manifest{Version: "0.1.0"})
	}))
	t.Cleanup(manifestSrv.Close)

	dataDir := t.TempDir()
	a, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   dataDir,
		MarketURL: "off",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	a.Updater.ChannelURLs = map[string]string{
		update.ChannelLatest: manifestSrv.URL + "/latest",
		update.ChannelStable: manifestSrv.URL + "/stable",
	}

	if s := a.Updater.Status(); s.Channel != update.ChannelLatest || s.ChannelLocked {
		t.Fatalf("initial status: %+v", s)
	}

	req := httptest.NewRequest(http.MethodPut, "/api/update/channel", strings.NewReader(`{"channel":"stable"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/update/channel status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got update.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Channel != update.ChannelStable {
		t.Fatalf("channel = %q, want %q", got.Channel, update.ChannelStable)
	}

	badReq := httptest.NewRequest(http.MethodPut, "/api/update/channel", strings.NewReader(`{"channel":"nightly"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	a.Server.Handler().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid channel status = %d, want 400", badRec.Code)
	}

	_ = a.listener.Close()
	_ = a.Store.Close()

	b, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   dataDir,
		MarketURL: "off",
	})
	if err != nil {
		t.Fatalf("reopen New: %v", err)
	}
	t.Cleanup(func() {
		_ = b.listener.Close()
		_ = b.Store.Close()
	})
	if s := b.Updater.Status(); s.Channel != update.ChannelStable || s.ChannelLocked {
		t.Fatalf("reopened status = %+v, want stable unlocked", s)
	}

	c, err := New(Options{
		Addr:          "127.0.0.1:0",
		DataDir:       t.TempDir(),
		MarketURL:     "off",
		UpdateChannel: "stable",
	})
	if err != nil {
		t.Fatalf("pinned New: %v", err)
	}
	t.Cleanup(func() {
		_ = c.listener.Close()
		_ = c.Store.Close()
	})
	if s := c.Updater.Status(); s.Channel != update.ChannelStable || !s.ChannelLocked {
		t.Fatalf("pinned status = %+v", s)
	}
	lockReq := httptest.NewRequest(http.MethodPut, "/api/update/channel", strings.NewReader(`{"channel":"latest"}`))
	lockReq.Header.Set("Content-Type", "application/json")
	lockRec := httptest.NewRecorder()
	c.Server.Handler().ServeHTTP(lockRec, lockReq)
	if lockRec.Code != http.StatusBadRequest {
		t.Fatalf("locked channel switch status = %d, want 400", lockRec.Code)
	}
}

func TestAutostartEndpoints(t *testing.T) {
	prevLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	enabled := false
	var setErr error
	a, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   t.TempDir(),
		MarketURL: "off",
		UpdateURL: "off",
		Desktop:   true,
		Autostart: func() bool { return enabled },
		SetAutostart: func(v bool) error {
			if setErr != nil {
				return setErr
			}
			enabled = v
			return nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		_ = a.listener.Close()
		_ = a.Store.Close()
	})
	h := a.Server.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/autostart", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/autostart status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Enabled {
		t.Fatalf("initial enabled = true, want false")
	}

	req := httptest.NewRequest(http.MethodPut, "/api/autostart", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/autostart status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.Enabled || !enabled {
		t.Fatalf("after enable: resp=%v, enabled=%v", resp.Enabled, enabled)
	}

	req = httptest.NewRequest(http.MethodPut, "/api/autostart", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing enabled PUT /api/autostart status = %d, want 400", rec.Code)
	}
	if !enabled {
		t.Fatalf("enabled changed on missing field")
	}

	setErr = errors.New("permission denied")
	req = httptest.NewRequest(http.MethodPut, "/api/autostart", strings.NewReader(`{"enabled":false}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("failing PUT /api/autostart status = %d, want 500", rec.Code)
	}
	if !enabled {
		t.Fatalf("enabled changed on error")
	}

	headless, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   t.TempDir(),
		MarketURL: "off",
		UpdateURL: "off",
	})
	if err != nil {
		t.Fatalf("headless New: %v", err)
	}
	t.Cleanup(func() {
		_ = headless.listener.Close()
		_ = headless.Store.Close()
	})
	rec = httptest.NewRecorder()
	headless.Server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/autostart", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("headless GET /api/autostart status = %d, want 404", rec.Code)
	}
}

func TestCheckUpdatePublishesStartAndDoneNotices(t *testing.T) {
	prevVersion := Version
	prevLogger := slog.Default()
	Version = "0.2.0"
	t.Cleanup(func() {
		Version = prevVersion
		slog.SetDefault(prevLogger)
	})

	manifestSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(update.Manifest{Version: "0.2.0"})
	}))
	t.Cleanup(manifestSrv.Close)

	a, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   t.TempDir(),
		MarketURL: "off",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		_ = a.listener.Close()
		_ = a.Store.Close()
	})
	a.Updater.ChannelURLs = map[string]string{
		update.ChannelLatest: manifestSrv.URL + "/latest",
		update.ChannelStable: manifestSrv.URL + "/stable",
	}

	ch, unsub := a.Engine.Subscribe()
	defer unsub()

	s := a.CheckUpdate(context.Background())
	if s.State != update.Current || s.Checking || s.CheckedAt == "" {
		t.Fatalf("CheckUpdate status = %+v", s)
	}

	var phases []string
	deadline := time.After(time.Second)
	for len(phases) < 2 {
		select {
		case m := <-ch:
			if m.Kind != "update_check" {
				continue
			}
			b, err := json.Marshal(m.Data)
			if err != nil {
				t.Fatal(err)
			}
			var n updateCheckNotice
			if err := json.Unmarshal(b, &n); err != nil {
				t.Fatal(err)
			}
			phases = append(phases, n.Phase)
			if n.Phase == "start" && !n.Status.Checking {
				t.Fatalf("start notice expected checking=true: %+v", n)
			}
			if n.Phase == "done" && (n.Status.State != update.Current || n.Status.Checking) {
				t.Fatalf("done notice unexpected status: %+v", n)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for update_check notices, got %v", phases)
		}
	}
	if phases[0] != "start" || phases[1] != "done" {
		t.Fatalf("phases = %v, want [start done]", phases)
	}
}

func TestUpdateSettingsPersistenceAndAPI(t *testing.T) {
	prevVersion := Version
	prevLogger := slog.Default()
	Version = "0.2.0"
	t.Cleanup(func() {
		Version = prevVersion
		slog.SetDefault(prevLogger)
	})

	dataDir := t.TempDir()
	a, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   dataDir,
		MarketURL: "off",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := a.Server.Handler()

	if s := a.Updater.Status(); !s.AutoCheck || s.AutoRestart {
		t.Fatalf("default update switches = %+v, want auto_check=true auto_restart=false", s)
	}

	badReq := httptest.NewRequest(http.MethodPut, "/api/update/settings", strings.NewReader(`{}`))
	badReq.Header.Set("Content-Type", "application/json")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("empty PUT /api/update/settings status = %d, want 400", badRec.Code)
	}

	req := httptest.NewRequest(http.MethodPut, "/api/update/settings", strings.NewReader(`{"auto_check":false}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/update/settings auto_check=false status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got update.Status
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AutoCheck || got.AutoRestart {
		t.Fatalf("after disabling auto_check: %+v", got)
	}

	req = httptest.NewRequest(http.MethodPut, "/api/update/settings", strings.NewReader(`{"auto_restart":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/update/settings auto_restart=true status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.AutoCheck || !got.AutoRestart {
		t.Fatalf("after enabling auto_restart: %+v", got)
	}

	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/api/update", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/update status = %d", getRec.Code)
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET /api/update: %v", err)
	}
	if got.AutoCheck || !got.AutoRestart {
		t.Fatalf("GET /api/update = %+v, want auto_check=false auto_restart=true", got)
	}

	_ = a.listener.Close()
	_ = a.Store.Close()

	b, err := New(Options{
		Addr:      "127.0.0.1:0",
		DataDir:   dataDir,
		MarketURL: "off",
	})
	if err != nil {
		t.Fatalf("reopen New: %v", err)
	}
	t.Cleanup(func() {
		_ = b.listener.Close()
		_ = b.Store.Close()
	})
	if s := b.Updater.Status(); s.AutoCheck || !s.AutoRestart {
		t.Fatalf("reopened update switches = %+v, want auto_check=false auto_restart=true", s)
	}
}
