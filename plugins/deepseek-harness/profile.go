package main

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const runProfile = "headless"

func dshHome() string {
	if d := os.Getenv("DSH_HOME"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".dsh")
}

type dshProfile struct {
	name, provider, model string
}

var (
	entryID   = regexp.MustCompile(`^- id:\s*["']?([^\s"'#]+)`)
	fieldLine = regexp.MustCompile(`(?m)^\s+(provider|model):\s*(.+)$`)
)

func modelEntries(profile string) (entries []string, chosen dshProfile) {
	chosen.name = profile
	raw, err := os.ReadFile(filepath.Join(dshHome(), "profiles", profile, "cordis.patch.yml"))
	if err != nil {
		return nil, chosen
	}
	var blocks []string
	for _, line := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "- "):
			blocks = append(blocks, line)
		case len(blocks) > 0 && !strings.HasPrefix(line, "#"):
			blocks[len(blocks)-1] += "\n" + line
		}
	}
	for _, b := range blocks {
		m := entryID.FindStringSubmatch(b)
		if m == nil {
			continue
		}
		if m[1] == "agent-default-model" {
			for _, f := range fieldLine.FindAllStringSubmatch(b, -1) {
				v := strings.Trim(strings.TrimSpace(strings.SplitN(f[2], " #", 2)[0]), `"'`)
				if f[1] == "provider" {
					chosen.provider = v
				} else {
					chosen.model = v
				}
			}
		} else if !strings.HasPrefix(m[1], "llm-") {
			continue
		}
		entries = append(entries, strings.TrimRight(b, "\n"))
	}
	return entries, chosen
}

type dshModel struct {
	provider, id, name string
}

func declaredModels(entries []string) []dshModel {
	clean := func(v string) string {
		return strings.Trim(strings.TrimSpace(strings.SplitN(v, " #", 2)[0]), `"'`)
	}
	var out []dshModel
	for _, e := range entries {
		if m := entryID.FindStringSubmatch(e); m == nil || !strings.HasPrefix(m[1], "llm-") {
			continue
		}
		at, provider := -1, ""
		for _, line := range strings.Split(e, "\n") {
			text := strings.TrimSpace(line)
			if text == "" || strings.HasPrefix(text, "#") {
				continue
			}
			indent := len(line) - len(strings.TrimLeft(line, " "))
			switch {
			case text == "providers:":
				at, provider = indent, ""
			case at < 0:
			case indent <= at:
				at = -1
			case indent == at+2 && strings.HasSuffix(text, ":"):
				provider = clean(strings.TrimSuffix(text, ":"))
			case provider != "" && strings.HasPrefix(text, "- id:"):
				out = append(out, dshModel{provider: provider, id: clean(strings.TrimPrefix(text, "- id:"))})
			case len(out) > 0 && out[len(out)-1].name == "" && strings.HasPrefix(text, "name:"):
				out[len(out)-1].name = clean(strings.TrimPrefix(text, "name:"))
			}
		}
	}
	return out
}

func listProfiles() []dshProfile {
	dirs, _ := os.ReadDir(filepath.Join(dshHome(), "profiles"))
	out := []dshProfile{}
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == runProfile {
			continue
		}
		if _, p := modelEntries(d.Name()); p.model != "" {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	_, own := modelEntries(runProfile)
	return append(out, own)
}

func allDeclaredModels() []dshModel {
	seen := map[string]bool{}
	var out []dshModel
	for _, p := range listProfiles() {
		entries, _ := modelEntries(p.name)
		for _, m := range declaredModels(entries) {
			key := m.provider + "/" + m.id
			if !seen[key] {
				seen[key] = true
				out = append(out, m)
			}
		}
	}
	return out
}

func providerEntries(provider string) []string {
	for _, p := range listProfiles() {
		if p.name == runProfile {
			continue
		}
		entries, _ := modelEntries(p.name)
		for _, m := range declaredModels(entries) {
			if m.provider == provider {
				var kept []string
				for _, e := range entries {
					if id := entryID.FindStringSubmatch(e); id != nil && strings.HasPrefix(id[1], "llm-") {
						kept = append(kept, e)
					}
				}
				return kept
			}
		}
	}
	return nil
}

var storedAuthEntries = []string{
	"- id: credentials\n  disabled: false",
	"- id: authorization\n  disabled: false",
	"- id: deepseek-account\n  disabled: false",
}

func overlay(profile, model, dataDir string) (string, error) {
	var borrowed []string
	if profile != "" && profile != runProfile {
		var p dshProfile
		if borrowed, p = modelEntries(profile); p.model == "" {
			return "", errors.New("DeepSeek Harness 的档案「" + profile + "」里没有选定模型。请在规则节点里换一个档案")
		}
	}
	if model != "" {
		provider, name, ok := strings.Cut(model, "/")
		if !ok || provider == "" || name == "" {
			return "", errors.New("模型「" + model + "」要写成 提供方/模型，例如 magpie/auto/glm-5.3 或 deepseek-official/deepseek-flash")
		}
		if len(borrowed) == 0 {
			borrowed = providerEntries(provider)
		}
		kept := borrowed[:0:0]
		for _, e := range borrowed {
			if m := entryID.FindStringSubmatch(e); m == nil || m[1] != "agent-default-model" {
				kept = append(kept, e)
			}
		}
		borrowed = append(kept, fmt.Sprintf("- id: agent-default-model\n  config:\n    provider: %q\n    model: %q", provider, name))
	}
	entries := make([]string, 0, len(storedAuthEntries)+len(borrowed))
	entries = append(entries, storedAuthEntries...)
	entries = append(entries, borrowed...)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	body := strings.Join(entries, "\n") + "\n"
	sum := sha1.Sum([]byte(body))
	path := filepath.Join(dataDir, fmt.Sprintf("harness-model-%x.patch.yml", sum[:4]))
	return path, os.WriteFile(path, []byte(body), 0o600)
}
