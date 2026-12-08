package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/dounx/cat/app"
	"github.com/dounx/cat/core/engine"
	"github.com/dounx/cat/core/update"
	"github.com/dounx/cat/desktop/autostart"
)

//go:embed assets/tray-template.png
var trayTemplate []byte

//go:embed assets/tray.png
var trayIcon []byte

//go:embed assets/appicon.png
var appIcon []byte

func main() {
	update.AwaitPredecessor()
	addr := flag.String("addr", envOr("CAT_ADDR", "127.0.0.1:7788"), "listen address")
	data := flag.String("data", os.Getenv("CAT_DATA"), "data directory (default ~/.cat)")
	plugins := flag.String("plugins", os.Getenv("CAT_PLUGINS"), "extra plugin directories")
	marketURL := flag.String("market", os.Getenv("CAT_MARKET"), "optional third-party plugin market index URL; \"off\" disables it")
	updateURL := flag.String("update", os.Getenv("CAT_UPDATE"), "update manifest URL; \"off\" never updates (default: active release channel)")
	updateChannel := flag.String("update-channel", os.Getenv("CAT_UPDATE_CHANNEL"), "release channel: latest (main) or stable (tags)")
	hidden := flag.Bool("hidden", false, "start in the tray without opening the window")
	uiDev := flag.String("ui-dev", os.Getenv("CAT_UI_DEV"), "frontend dev server URL to proxy the UI to (development)")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	var startOnce sync.Once
	var winMu sync.Mutex
	var window *application.WebviewWindow
	var windowShown atomic.Bool
	windowShown.Store(!*hidden)
	var openAt func(string)

	instanceID := "com.dounx.cat"
	if *uiDev != "" {
		instanceID += ".dev"
	}
	wails := application.New(application.Options{
		Name: "Cat",
		Icon: appIcon,
		Mac: application.MacOptions{
			ActivationPolicy: application.ActivationPolicyAccessory,
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               instanceID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { go openAt("") },
		},
	})
	wails.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		go openAt("")
	})
	wails.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		startOnce.Do(func() {
			close(started)
			if !*hidden {
				go openAt("")
			}
		})
	})

	var secrets engine.Secrets
	if k := (keychain{service: "Cat Event Hub"}); k.usable() {
		secrets = k
	}
	var logDir string
	hub, err := app.New(app.Options{
		Addr: *addr, DataDir: *data, PluginDirs: filepath.SplitList(*plugins),
		Secrets: secrets, Desktop: true, UIDev: *uiDev, MarketURL: *marketURL, UpdateURL: *updateURL, UpdateChannel: *updateChannel,
		OpenURL: func(url string) error { return wails.Browser.OpenURL(url) },
		OpenLogs: func() error {
			if logDir == "" {
				return errors.New("日志目录不可用")
			}
			return openPath(logDir)
		},
		Autostart:    autostart.Enabled,
		SetAutostart: autostart.Set,
	})
	if err != nil {
		slog.Error("cat cannot start", "err", err)
		os.Exit(1)
	}
	if hub.LogPath != "" {
		logDir = filepath.Dir(hub.LogPath)
	}
	if secrets == nil {
		slog.Warn("no system credential store; secrets are kept in a private file instead")
	}

	var restarting atomic.Bool
	relaunch := func(keepHidden bool) {
		if !restarting.CompareAndSwap(false, true) {
			return
		}
		exe := hub.Updater.Exe
		if exe == "" {
			if p, err := os.Executable(); err == nil {
				if resolved, err := filepath.EvalSymlinks(p); err == nil {
					p = resolved
				}
				exe = p
			}
		}
		if exe == "" {
			restarting.Store(false)
			slog.Error("cat cannot restart: executable path unavailable")
			return
		}
		if err := update.Spawn(exe, restartArgs(os.Args[1:], keepHidden)); err != nil {
			restarting.Store(false)
			slog.Error("cat did not restart", "err", err)
			return
		}
		wails.Quit()
	}
	hub.Updater.Restart = func() { relaunch(!windowShown.Load()) }

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := hub.Run(ctx); err != nil {
			slog.Error("hub stopped", "err", err)
		}
	}()

	openAt = func(path string) {
		select {
		case <-started:
		case <-ctx.Done():
			return
		}
		winMu.Lock()
		defer winMu.Unlock()
		windowShown.Store(true)
		setWindowActivationPolicy(true)
		if window == nil {
			w := wails.Window.NewWithOptions(mainWindowOptions(hub.URL() + path))
			w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
				winMu.Lock()
				defer winMu.Unlock()
				w.Hide()
				windowShown.Store(false)
				setWindowActivationPolicy(false)
				e.Cancel()
			})
			var focusOnce sync.Once
			w.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
				focusOnce.Do(func() {
					if windowShown.Load() {
						w.Show()
						activateApp()
						w.Focus()
					}
				})
			})
			window = w
			return
		}
		if path != "" {
			window.SetURL(hub.URL() + path)
		}
		if window.IsMinimised() {
			window.UnMinimise()
		}
		window.Show()
		activateApp()
		window.Focus()
	}

	tray := wails.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayTemplate)
	} else {
		tray.SetIcon(trayIcon)
	}

	pausedDot := statusDotPNG(color.RGBA{R: 245, G: 158, B: 11, A: 255})
	errorDot := statusDotPNG(color.RGBA{R: 239, G: 68, B: 68, A: 255})

	menu := wails.NewMenu()
	populateMenu := func(st trayState) {
		menu.Clear()
		hasStatus := st.Paused || st.TroubleLabel != ""
		if st.Paused {
			item := menu.Add("已暂停规则执行")
			item.SetEnabled(false)
			item.SetBitmap(pausedDot)
		}
		if st.TroubleLabel != "" {
			item := menu.Add(st.TroubleLabel)
			item.SetTooltip(st.TroubleTooltip)
			item.SetBitmap(errorDot)
			item.OnClick(func(*application.Context) { openAt("/connections") })
		}
		if hasStatus {
			menu.AddSeparator()
		}
		menu.Add("打开 Cat").OnClick(func(*application.Context) { openAt("") })
		menu.AddSeparator()
		if st.Paused {
			menu.Add("恢复").OnClick(func(*application.Context) { hub.Engine.SetPaused(false) })
		} else {
			menu.Add("暂停").OnClick(func(*application.Context) { hub.Engine.SetPaused(true) })
		}
		menu.Add("重启").OnClick(func(*application.Context) { relaunch(!windowShown.Load()) })
		menu.AddSeparator()
		menu.Add("退出").OnClick(func(*application.Context) { wails.Quit() })
	}

	initial := traySummary(hub.Engine.Plugins(), hub.Engine.Instances(), hub.Engine.Paused())
	tray.SetLabel(initial.Label)
	tray.SetTooltip(initial.Tooltip)
	populateMenu(initial)
	tray.SetMenu(menu)

	ch, stopSub := hub.Engine.Subscribe()
	go func() {
		defer stopSub()
		select {
		case <-started:
		case <-ctx.Done():
			return
		}
		last := initial
		refresh := func() {
			st := traySummary(hub.Engine.Plugins(), hub.Engine.Instances(), hub.Engine.Paused())
			if st == last {
				return
			}
			last = st
			tray.SetLabel(st.Label)
			tray.SetTooltip(st.Tooltip)
			populateMenu(st)
			menu.Update()
		}
		refresh()
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-ch:
				if m.Kind == "instance" || m.Kind == "plugins" || m.Kind == "engine" {
					refresh()
				}
			}
		}
	}()

	err = wails.Run()
	cancel()
	<-done
	if err != nil {
		slog.Error("cat stopped", "err", err)
		os.Exit(1)
	}
}

func mainWindowOptions(url string) application.WebviewWindowOptions {
	return application.WebviewWindowOptions{
		Title:     "Cat",
		Width:     1180,
		Height:    760,
		MinWidth:  860,
		MinHeight: 560,
		URL:       url,
		Mac: application.MacWindow{
			CollectionBehavior: application.MacWindowCollectionBehaviorMoveToActiveSpace |
				application.MacWindowCollectionBehaviorManaged |
				application.MacWindowCollectionBehaviorParticipatesInCycle |
				application.MacWindowCollectionBehaviorFullScreenPrimary,
		},
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
