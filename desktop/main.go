package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"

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

	var window *application.WebviewWindow
	show := func() {
		if window != nil {
			if window.IsMinimised() {
				window.UnMinimise()
			}
			window.Show()
			window.Focus()
		}
	}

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
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() },
		},
	})
	wails.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		show()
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
	hub.Updater.Restart = func() {
		var args []string
		for _, a := range os.Args[1:] {
			if a != "-hidden" && a != "--hidden" {
				args = append(args, a)
			}
		}
		if err := update.Spawn(hub.Updater.Exe, args); err != nil {
			slog.Error("the updated app did not start", "err", err)
			return
		}
		wails.Quit()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := hub.Run(ctx); err != nil {
			slog.Error("hub stopped", "err", err)
		}
	}()

	window = wails.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Cat", Width: 1180, Height: 760, MinWidth: 860, MinHeight: 560,
		URL: hub.URL(), Hidden: *hidden,
	})
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})
	if !*hidden {
		var focusOnce sync.Once
		window.OnWindowEvent(events.Mac.WebViewDidFinishNavigation, func(*application.WindowEvent) {
			focusOnce.Do(func() {
				window.Focus()
			})
		})
	}

	tray := wails.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayTemplate)
	} else {
		tray.SetIcon(trayIcon)
	}
	tray.SetTooltip("Cat 事件中心")
	openAt := func(path string) {
		if window != nil {
			window.SetURL(hub.URL() + path)
		}
		show()
	}
	menu := wails.NewMenu()
	troubleItem := menu.Add("")
	troubleItem.SetHidden(true)
	troubleItem.OnClick(func(*application.Context) { openAt("/connections") })
	menu.Add("打开 Cat").OnClick(func(*application.Context) { show() })
	menu.Add("设置…").OnClick(func(*application.Context) { openAt("/settings") })
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(*application.Context) { wails.Quit() })
	tray.SetMenu(menu)

	go func() {
		ch, stopSub := hub.Engine.Subscribe()
		defer stopSub()
		var lastLabel, lastTip, lastItem string
		refresh := func() {
			label, tip, item := traySummary(hub.Engine.Plugins(), hub.Engine.Instances())
			if label == lastLabel && tip == lastTip && item == lastItem {
				return
			}
			lastLabel, lastTip, lastItem = label, tip, item
			tray.SetLabel(label)
			tray.SetTooltip(tip)
			if item == "" {
				troubleItem.SetHidden(true)
			} else {
				troubleItem.SetLabel(item)
				troubleItem.SetHidden(false)
			}
			menu.Update()
		}
		refresh()
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-ch:
				if m.Kind == "instance" || m.Kind == "plugins" {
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

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
