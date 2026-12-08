package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math"
	"os/exec"
	"runtime"
	"strings"

	"github.com/dounx/cat/core/engine"
	"github.com/dounx/cat/core/plugin"
)

type trayState struct {
	Label          string
	Tooltip        string
	Paused         bool
	TroubleCount   int
	TroubleLabel   string
	TroubleTooltip string
}

func traySummary(plugins []plugin.Manifest, instances []engine.InstanceView, paused bool) trayState {
	byID := make(map[string]plugin.Manifest, len(plugins))
	for _, p := range plugins {
		byID[p.ID] = p
	}
	var names []string
	for _, inst := range instances {
		if !inst.Enabled || inst.Status != engine.StatusError {
			continue
		}
		if m, ok := byID[inst.Plugin]; ok && (m.Singleton || (m.DefaultInstance && inst.ID == m.ID)) {
			continue
		}
		name := inst.Name
		if name == "" {
			name = inst.ID
		}
		names = append(names, name)
	}

	st := trayState{
		Tooltip:      "Cat 事件中心",
		Paused:       paused,
		TroubleCount: len(names),
	}

	var labelParts []string
	var tipParts []string
	tipParts = append(tipParts, "Cat 事件中心")

	if paused {
		labelParts = append(labelParts, "已暂停")
		tipParts = append(tipParts, "已暂停规则执行")
	}
	if len(names) > 0 {
		shown := names
		suffix := ""
		if len(shown) > 3 {
			shown = shown[:3]
			suffix = " 等"
		}
		joined := strings.Join(shown, "、") + suffix
		labelParts = append(labelParts, "⚠")
		tipParts = append(tipParts, fmt.Sprintf("%d 个接入异常：%s", len(names), joined))
		st.TroubleLabel = fmt.Sprintf("%d 个接入异常", len(names))
		st.TroubleTooltip = joined + " — 点击查看接入状态"
	}
	if len(labelParts) > 0 {
		st.Label = " " + strings.Join(labelParts, " ")
	}
	st.Tooltip = strings.Join(tipParts, " · ")
	return st
}

func restartArgs(orig []string, keepHidden bool) []string {
	out := make([]string, 0, len(orig)+1)
	for _, a := range orig {
		if a == "-hidden" || a == "--hidden" || strings.HasPrefix(a, "-hidden=") || strings.HasPrefix(a, "--hidden=") {
			continue
		}
		out = append(out, a)
	}
	if keepHidden {
		out = append(out, "-hidden")
	}
	return out
}

func statusDotPNG(c color.RGBA) []byte {
	scale := 1
	if runtime.GOOS == "darwin" {
		scale = 2
	}
	return renderStatusDotPNG(c, scale)
}

func renderStatusDotPNG(c color.RGBA, scale int) []byte {
	if scale < 1 {
		scale = 1
	}
	size := 12 * scale
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	cx := float64(size-1) / 2
	cy := float64(size-1) / 2
	radius := 3.5 * float64(scale)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dist := math.Hypot(float64(x)-cx, float64(y)-cy)
			cov := radius + 0.5 - dist
			if cov <= 0 {
				continue
			}
			if cov > 1 {
				cov = 1
			}
			a := uint8(math.Round(cov * float64(c.A)))
			img.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: a})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	raw := buf.Bytes()
	if scale <= 1 {
		return raw
	}
	return withPNGDPI(raw, 72*scale)
}

func withPNGDPI(data []byte, dpi int) []byte {
	const ihdrEnd = 8 + 4 + 4 + 13 + 4
	if len(data) < ihdrEnd {
		return data
	}
	ppm := uint32(math.Round(float64(dpi) / 0.0254))
	var payload [9]byte
	binary.BigEndian.PutUint32(payload[0:4], ppm)
	binary.BigEndian.PutUint32(payload[4:8], ppm)
	payload[8] = 1

	chunk := make([]byte, 4+4+len(payload)+4)
	binary.BigEndian.PutUint32(chunk[0:4], uint32(len(payload)))
	copy(chunk[4:8], "pHYs")
	copy(chunk[8:17], payload[:])
	binary.BigEndian.PutUint32(chunk[17:21], crc32.ChecksumIEEE(chunk[4:17]))

	out := make([]byte, 0, len(data)+len(chunk))
	out = append(out, data[:ihdrEnd]...)
	out = append(out, chunk...)
	out = append(out, data[ihdrEnd:]...)
	return out
}

func openPath(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("explorer", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
