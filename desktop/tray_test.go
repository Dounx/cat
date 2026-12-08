package main

import (
	"bytes"
	"image/color"
	"image/png"
	"reflect"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/dounx/cat/core/engine"
	"github.com/dounx/cat/core/plugin"
	"github.com/dounx/cat/core/store"
)

func TestTraySummary(t *testing.T) {
	plugins := []plugin.Manifest{
		{ID: "http", Singleton: true},
		{ID: "rss", DefaultInstance: true},
		{ID: "telegram"},
		{ID: "websocket"},
	}

	st := traySummary(plugins, []engine.InstanceView{
		{Instance: store.Instance{ID: "http", Plugin: "http", Name: "HTTP", Enabled: true}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "rss", Plugin: "rss", Name: "RSS", Enabled: true}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "tg-off", Plugin: "telegram", Name: "Disabled Bot", Enabled: false}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "tg-ok", Plugin: "telegram", Name: "Main Bot", Enabled: true}, Status: engine.StatusRunning},
	}, false)
	if st.Label != "" || st.Tooltip != "Cat 事件中心" || st.TroubleLabel != "" || st.Paused {
		t.Fatalf("healthy summary = %+v", st)
	}

	st = traySummary(plugins, []engine.InstanceView{
		{Instance: store.Instance{ID: "tg-ok", Plugin: "telegram", Name: "Main Bot", Enabled: true}, Status: engine.StatusRunning},
	}, true)
	if st.Label != " 已暂停" || st.Tooltip != "Cat 事件中心 · 已暂停规则执行" || !st.Paused || st.TroubleLabel != "" {
		t.Fatalf("paused summary = %+v", st)
	}

	st = traySummary(plugins, []engine.InstanceView{
		{Instance: store.Instance{ID: "tg-1", Plugin: "telegram", Name: "Ops Bot", Enabled: true}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "ws-1", Plugin: "websocket", Name: "Gateway", Enabled: true}, Status: engine.StatusError},
	}, false)
	if st.Label != " ⚠" {
		t.Fatalf("label = %q", st.Label)
	}
	if !strings.Contains(st.Tooltip, "2 个接入异常") || !strings.Contains(st.Tooltip, "Ops Bot、Gateway") {
		t.Fatalf("tooltip = %q", st.Tooltip)
	}
	if st.TroubleLabel != "2 个接入异常" {
		t.Fatalf("troubleLabel = %q", st.TroubleLabel)
	}
	if !strings.Contains(st.TroubleTooltip, "Ops Bot、Gateway") {
		t.Fatalf("troubleTooltip = %q", st.TroubleTooltip)
	}

	st = traySummary(plugins, []engine.InstanceView{
		{Instance: store.Instance{ID: "tg-1", Plugin: "telegram", Name: "Ops Bot", Enabled: true}, Status: engine.StatusError},
	}, true)
	if st.Label != " 已暂停 ⚠" || !strings.Contains(st.Tooltip, "已暂停规则执行") || !strings.Contains(st.Tooltip, "1 个接入异常：Ops Bot") {
		t.Fatalf("paused + troubled summary = %+v", st)
	}

	st4 := traySummary(plugins, []engine.InstanceView{
		{Instance: store.Instance{ID: "a", Plugin: "telegram", Name: "A", Enabled: true}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "b", Plugin: "telegram", Name: "B", Enabled: true}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "c", Plugin: "telegram", Name: "C", Enabled: true}, Status: engine.StatusError},
		{Instance: store.Instance{ID: "d", Plugin: "telegram", Name: "D", Enabled: true}, Status: engine.StatusError},
	}, false)
	if !strings.Contains(st4.Tooltip, "4 个接入异常：A、B、C 等") {
		t.Fatalf("st4 tooltip = %q", st4.Tooltip)
	}
}

func TestRestartArgs(t *testing.T) {
	cases := []struct {
		orig       []string
		keepHidden bool
		want       []string
	}{
		{[]string{"-addr", "127.0.0.1:8080"}, false, []string{"-addr", "127.0.0.1:8080"}},
		{[]string{"-addr", "127.0.0.1:8080"}, true, []string{"-addr", "127.0.0.1:8080", "-hidden"}},
		{[]string{"-hidden", "-data", "/tmp/cat"}, false, []string{"-data", "/tmp/cat"}},
		{[]string{"--hidden=true", "-data", "/tmp/cat"}, true, []string{"-data", "/tmp/cat", "-hidden"}},
		{[]string{"-hidden=false"}, true, []string{"-hidden"}},
	}
	for _, tc := range cases {
		got := restartArgs(tc.orig, tc.keepHidden)
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("restartArgs(%v, %v) = %v, want %v", tc.orig, tc.keepHidden, got, tc.want)
		}
	}
}

func TestStatusDotPNG(t *testing.T) {
	data := renderStatusDotPNG(color.RGBA{R: 239, G: 68, B: 68, A: 255}, 2)
	if !bytes.Contains(data, []byte("pHYs")) {
		t.Fatal("expected Retina pHYs chunk in 2x PNG")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("png decode: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 24 || b.Dy() != 24 {
		t.Fatalf("bounds = %v, want 24x24", b)
	}
	_, _, _, centerA := img.At(12, 12).RGBA()
	_, _, _, cornerA := img.At(0, 0).RGBA()
	if centerA == 0 || cornerA != 0 {
		t.Fatalf("unexpected alpha center=%d corner=%d", centerA, cornerA)
	}
}

func TestMainWindowOptions(t *testing.T) {
	opts := mainWindowOptions("http://127.0.0.1:7788")
	if opts.URL != "http://127.0.0.1:7788" || opts.Hidden {
		t.Fatalf("unexpected window options: %+v", opts)
	}
	wantBehavior := application.MacWindowCollectionBehaviorMoveToActiveSpace |
		application.MacWindowCollectionBehaviorManaged |
		application.MacWindowCollectionBehaviorParticipatesInCycle |
		application.MacWindowCollectionBehaviorFullScreenPrimary
	if opts.Mac.CollectionBehavior != wantBehavior {
		t.Fatalf("collectionBehavior = %d, want %d", opts.Mac.CollectionBehavior, wantBehavior)
	}
}
