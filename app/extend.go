package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dounx/cat/core/api"
	"github.com/dounx/cat/core/market"
	"github.com/dounx/cat/core/mcp"
	"github.com/dounx/cat/core/pluginhost"
	"github.com/dounx/cat/core/update"
)

func (a *App) extend() error {
	dirs := append([]string{}, a.opts.PluginDirs...)
	dirs = append(dirs, a.PluginDir())
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), "plugins"))
	}
	if err := os.MkdirAll(a.PluginDir(), 0o755); err != nil {
		return err
	}
	a.Plugins = pluginhost.New(a.Engine, dirs...)
	for _, err := range a.Plugins.Scan() {
		slog.Warn("plugin skipped", "err", err)
	}
	a.Server.Extend(a.pluginRoutes)
	mk := market.New(a.opts.MarketURL, a.PluginDir(), a.Plugins, a.Engine)
	mk.URLFunc = func() string {
		if v := strings.TrimSpace(a.opts.MarketURL); v != "" {
			if strings.EqualFold(v, "off") {
				return ""
			}
			return v
		}
		if v, ok := a.Engine.Store.KVGet("settings", "market_url"); ok && strings.TrimSpace(v) != "" {
			if strings.EqualFold(strings.TrimSpace(v), "off") {
				return ""
			}
			return strings.TrimSpace(v)
		}
		return market.DefaultURL
	}
	a.Server.Extend(func(mux *http.ServeMux) {
		mux.HandleFunc("GET /api/market", func(w http.ResponseWriter, r *http.Request) {
			eff := mk.EffectiveURL()
			locked := strings.TrimSpace(a.opts.MarketURL) != ""
			if eff == "" {
				api.WriteJSON(w, 200, map[string]any{
					"configured":  false,
					"url":         "",
					"default_url": market.DefaultURL,
					"locked":      locked,
					"plugins":     []any{},
				})
				return
			}
			list, err := mk.List(r.Context())
			if err != nil {
				api.WriteJSON(w, 200, map[string]any{
					"configured":  true,
					"url":         eff,
					"default_url": market.DefaultURL,
					"locked":      locked,
					"error":       err.Error(),
					"plugins":     []any{},
				})
				return
			}
			api.WriteJSON(w, 200, map[string]any{
				"configured":  true,
				"url":         eff,
				"default_url": market.DefaultURL,
				"locked":      locked,
				"plugins":     list,
			})
		})
		mux.HandleFunc("POST /api/market/{id}/install", func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			var last time.Time
			err := mk.Install(r.Context(), id, func(done, total int64) {
				if time.Since(last) > 200*time.Millisecond || done == total {
					last = time.Now()
					a.Engine.Publish("download", map[string]any{"plugin": id, "done": done, "total": total})
				}
			})
			if err != nil {
				api.WriteErr(w, 400, err.Error())
				return
			}
			api.WriteJSON(w, 200, map[string]bool{"ok": true})
		})
		mux.HandleFunc("DELETE /api/market/{id}", func(w http.ResponseWriter, r *http.Request) {
			if err := mk.Uninstall(r.PathValue("id")); err != nil {
				api.WriteErr(w, 400, err.Error())
				return
			}
			api.WriteJSON(w, 200, map[string]bool{"ok": true})
		})
	})
	a.Server.Extend(a.mcpRoutes)
	kind := update.Catd
	if a.opts.Desktop {
		kind = update.Desktop
	}
	a.Updater = update.New(a.opts.UpdateURL, Version, kind, filepath.Join(a.DataDir, "update"))
	if a.opts.UpdateURL == "" {
		ch := update.DefaultChannel
		locked := false
		if raw := strings.TrimSpace(a.opts.UpdateChannel); raw != "" {
			if norm, err := update.NormalizeChannel(raw); err == nil {
				ch = norm
				locked = true
			} else {
				slog.Warn("ignoring invalid update channel", "channel", raw, "err", err)
			}
		}
		if !locked {
			if saved, ok := a.Engine.Store.KVGet("settings", "update_channel"); ok && strings.TrimSpace(saved) != "" {
				if norm, err := update.NormalizeChannel(saved); err == nil {
					ch = norm
				}
			}
		}
		_ = a.Updater.ConfigureChannel(ch, locked)
	}
	autoCheck := true
	if saved, ok := a.Engine.Store.KVGet("settings", "update_auto_check"); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(saved)); err == nil {
			autoCheck = b
		}
	}
	autoRestart := false
	if saved, ok := a.Engine.Store.KVGet("settings", "update_auto_restart"); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(saved)); err == nil {
			autoRestart = b
		}
	}
	a.Updater.ConfigureAuto(autoCheck, autoRestart)
	a.Updater.CanAutoRestart = func() bool {
		return a.Engine.ActiveRuns() == 0
	}
	var told string
	a.Updater.Changed = func(s update.Status) {
		if !s.Checking {
			if state := s.State + "|" + s.Channel + "|" + s.Latest; state != told {
				told = state
				slog.Info("update", "state", s.State, "channel", s.Channel, "running", s.Version, "latest", s.Latest, "reason", s.Reason)
			}
		}
		a.Engine.Publish("update", s)
	}
	a.Server.Extend(a.updateRoutes)
	a.Server.Desktop = a.opts.Desktop
	if open := a.opts.OpenURL; open != nil {
		a.Server.Extend(func(mux *http.ServeMux) {
			mux.HandleFunc("POST /api/open-url", func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					URL string `json:"url"`
				}
				if !api.ReadJSON(w, r, &body) {
					return
				}
				if !strings.HasPrefix(body.URL, "https://") && !strings.HasPrefix(body.URL, "http://") {
					api.WriteErr(w, 400, "only http(s) links can be opened")
					return
				}
				if err := open(body.URL); err != nil {
					api.WriteErr(w, 500, err.Error())
					return
				}
				api.WriteJSON(w, 200, map[string]bool{"ok": true})
			})
		})
	}
	if openLogs := a.opts.OpenLogs; openLogs != nil {
		a.Server.Extend(func(mux *http.ServeMux) {
			mux.HandleFunc("POST /api/open-logs", func(w http.ResponseWriter, r *http.Request) {
				if err := openLogs(); err != nil {
					api.WriteErr(w, 500, err.Error())
					return
				}
				api.WriteJSON(w, 200, map[string]bool{"ok": true})
			})
		})
	}
	if getAuto, setAuto := a.opts.Autostart, a.opts.SetAutostart; getAuto != nil && setAuto != nil {
		var autoMu sync.Mutex
		a.Server.Extend(func(mux *http.ServeMux) {
			mux.HandleFunc("GET /api/autostart", func(w http.ResponseWriter, r *http.Request) {
				autoMu.Lock()
				on := getAuto()
				autoMu.Unlock()
				api.WriteJSON(w, 200, map[string]bool{"enabled": on})
			})
			mux.HandleFunc("PUT /api/autostart", func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Enabled *bool `json:"enabled"`
				}
				if !api.ReadJSON(w, r, &body) {
					return
				}
				if body.Enabled == nil {
					api.WriteErr(w, 400, "missing enabled")
					return
				}
				autoMu.Lock()
				err := setAuto(*body.Enabled)
				on := false
				if err == nil {
					on = getAuto()
				}
				autoMu.Unlock()
				if err != nil {
					api.WriteErr(w, 500, err.Error())
					return
				}
				api.WriteJSON(w, 200, map[string]bool{"enabled": on})
			})
		})
	}
	return nil
}

func (a *App) MCPURL() string {
	u := a.URL() + "/api/mcp"
	if a.opts.Token != "" {
		u += "?token=" + url.QueryEscape(a.opts.Token)
	}
	return u
}

func (a *App) mcpRoutes(mux *http.ServeMux) {
	mux.Handle("/api/mcp", &mcp.Server{Engine: a.Engine, Version: Version})
	list := func() []mcp.Status {
		out := []mcp.Status{}
		for _, h := range mcp.Harnesses() {
			out = append(out, mcp.StatusOf(h, a.MCPURL()))
		}
		return out
	}
	mux.HandleFunc("GET /api/mcp/harnesses", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, map[string]any{"url": a.MCPURL(), "harnesses": list()})
	})
	mux.HandleFunc("POST /api/mcp/harnesses/install-all", func(w http.ResponseWriter, r *http.Request) {
		res := mcp.InstallAll(r.Context(), a.MCPURL())
		api.WriteJSON(w, 200, map[string]any{
			"url":       a.MCPURL(),
			"harnesses": list(),
			"changed":   res.Changed,
			"failed":    res.Failed,
		})
	})
	mux.HandleFunc("POST /api/mcp/harnesses/uninstall-all", func(w http.ResponseWriter, r *http.Request) {
		res := mcp.UninstallAll(r.Context())
		api.WriteJSON(w, 200, map[string]any{
			"url":       a.MCPURL(),
			"harnesses": list(),
			"changed":   res.Changed,
			"failed":    res.Failed,
		})
	})
	mux.HandleFunc("POST /api/mcp/harnesses/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := mcp.Install(r.Context(), r.PathValue("id"), a.MCPURL()); err != nil {
			api.WriteErr(w, 400, err.Error())
			return
		}
		api.WriteJSON(w, 200, map[string]any{"url": a.MCPURL(), "harnesses": list()})
	})
	mux.HandleFunc("DELETE /api/mcp/harnesses/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := mcp.Uninstall(r.Context(), r.PathValue("id")); err != nil {
			api.WriteErr(w, 400, err.Error())
			return
		}
		api.WriteJSON(w, 200, map[string]any{"url": a.MCPURL(), "harnesses": list()})
	})
}

func (a *App) SetUpdateChannel(channel string) (update.Status, error) {
	norm, err := update.NormalizeChannel(channel)
	if err != nil {
		return a.Updater.Status(), err
	}
	if cur := a.Updater.Status(); cur.ChannelLocked {
		return cur, errors.New("更新通道已由启动参数固定")
	}
	if err := a.Engine.Store.KVSet("settings", "update_channel", norm); err != nil {
		return a.Updater.Status(), err
	}
	if err := a.Updater.SetChannel(norm); err != nil {
		return a.Updater.Status(), err
	}
	return a.Updater.Status(), nil
}

func (a *App) SetUpdateSettings(autoCheck, autoRestart *bool) (update.Status, error) {
	if autoCheck == nil && autoRestart == nil {
		return a.Updater.Status(), errors.New("缺少更新开关参数")
	}
	if autoCheck != nil {
		if err := a.Engine.Store.KVSet("settings", "update_auto_check", strconv.FormatBool(*autoCheck)); err != nil {
			return a.Updater.Status(), err
		}
	}
	if autoRestart != nil {
		if err := a.Engine.Store.KVSet("settings", "update_auto_restart", strconv.FormatBool(*autoRestart)); err != nil {
			return a.Updater.Status(), err
		}
	}
	if autoCheck != nil {
		a.Updater.SetAutoCheck(*autoCheck)
	}
	if autoRestart != nil {
		a.Updater.SetAutoRestart(*autoRestart)
	}
	return a.Updater.Status(), nil
}

type updateCheckNotice struct {
	Phase  string        `json:"phase"`
	Status update.Status `json:"status"`
}

func (a *App) CheckUpdate(ctx context.Context) update.Status {
	return a.checkUpdate(ctx, true, true)
}

func (a *App) checkUpdate(ctx context.Context, announceStart, announceDone bool) update.Status {
	cur := a.Updater.Status()
	if cur.State == update.Off || cur.State == update.Restarting || cur.State == update.Downloading {
		if announceDone {
			a.Engine.Publish("update_check", updateCheckNotice{Phase: "done", Status: cur})
		}
		return cur
	}
	if announceStart {
		cur.Checking = true
		a.Engine.Publish("update_check", updateCheckNotice{Phase: "start", Status: cur})
	}
	s, completed := a.Updater.CheckCompleted(ctx)
	if announceDone && completed {
		a.Engine.Publish("update_check", updateCheckNotice{Phase: "done", Status: s})
	}
	return s
}

func (a *App) updateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, a.Updater.Status())
	})
	mux.HandleFunc("PUT /api/update/channel", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Channel string `json:"channel"`
		}
		if !api.ReadJSON(w, r, &body) {
			return
		}
		s, err := a.SetUpdateChannel(body.Channel)
		if err != nil {
			api.WriteErr(w, 400, err.Error())
			return
		}
		if s.State != update.Off {
			go a.checkUpdate(context.Background(), false, true)
		}
		api.WriteJSON(w, 200, s)
	})
	mux.HandleFunc("PUT /api/update/settings", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AutoCheck   *bool `json:"auto_check"`
			AutoRestart *bool `json:"auto_restart"`
		}
		if !api.ReadJSON(w, r, &body) {
			return
		}
		if body.AutoCheck == nil && body.AutoRestart == nil {
			api.WriteErr(w, 400, "missing auto_check or auto_restart")
			return
		}
		s, err := a.SetUpdateSettings(body.AutoCheck, body.AutoRestart)
		if err != nil {
			api.WriteErr(w, 500, err.Error())
			return
		}
		api.WriteJSON(w, 200, s)
	})
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, a.checkUpdate(context.Background(), false, false))
	})
	mux.HandleFunc("POST /api/update/apply", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Updater.Apply(); err != nil {
			api.WriteErr(w, 400, err.Error())
			return
		}
		api.WriteJSON(w, 200, a.Updater.Status())
	})
}

func (a *App) PluginDir() string { return filepath.Join(a.DataDir, "plugins") }

func (a *App) pluginRoutes(mux *http.ServeMux) {
	ph := a.Plugins
	mux.HandleFunc("POST /api/plugins/rescan", func(w http.ResponseWriter, r *http.Request) {
		var problems []string
		for _, err := range ph.Scan() {
			problems = append(problems, err.Error())
		}
		a.Engine.Publish("plugins", map[string]any{"changed": true})
		api.WriteJSON(w, 200, map[string]any{"plugins": a.Engine.Plugins(), "problems": problems})
	})
	mux.HandleFunc("POST /api/setup", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Plugin     string `json:"plugin"`
			InstanceID string `json:"instance_id"`
			Name       string `json:"name"`
		}
		if !api.ReadJSON(w, r, &body) {
			return
		}
		view, err := ph.StartSetup(body.Plugin, body.InstanceID, body.Name)
		if err != nil {
			api.WriteErr(w, 400, err.Error())
			return
		}
		api.WriteJSON(w, 200, view)
	})
	mux.HandleFunc("GET /api/setup/{id}", func(w http.ResponseWriter, r *http.Request) {
		view, ok := ph.Setup(r.PathValue("id"))
		if !ok {
			api.WriteErr(w, 404, "setup session not found")
			return
		}
		api.WriteJSON(w, 200, view)
	})
	mux.HandleFunc("POST /api/setup/{id}/answer", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Values map[string]any `json:"values"`
			Cancel bool           `json:"cancel"`
		}
		if !api.ReadJSON(w, r, &body) {
			return
		}
		if body.Cancel {
			ph.CancelSetup(r.PathValue("id"))
		} else if err := ph.AnswerSetup(r.PathValue("id"), body.Values); err != nil {
			api.WriteErr(w, 409, err.Error())
			return
		}
		view, _ := ph.Setup(r.PathValue("id"))
		api.WriteJSON(w, 200, view)
	})
}
