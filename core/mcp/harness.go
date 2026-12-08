package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Harness struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about"`

	find      func() (string, bool)
	installed func() (url string, ok bool)
	install   func(ctx context.Context, at, url string) error
	uninstall func(ctx context.Context, at string) error
}

type Status struct {
	Harness
	Found     bool   `json:"found"`
	Installed bool   `json:"installed"`
	URL       string `json:"url,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
}

func Harnesses() []Harness {
	return []Harness{claude(), claudeApp(), cursor(), windsurf(), antigravity(), codex(), dsh()}
}

func StatusOf(h Harness, url string) Status {
	st := Status{Harness: h}
	_, st.Found = h.find()
	st.URL, st.Installed = h.installed()
	st.Stale = st.Installed && st.URL != url
	if !st.Installed {
		st.URL = ""
	}
	return st
}

type ActionFailure struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

type BatchResult struct {
	Changed []string        `json:"changed"`
	Failed  []ActionFailure `json:"failed"`
}

func Install(ctx context.Context, id, url string) error {
	h, err := findByID(id)
	if err != nil {
		return err
	}
	return installHarness(ctx, h, url)
}

func installHarness(ctx context.Context, h Harness, url string) error {
	at, ok := h.find()
	if !ok {
		return errors.New("这台机器上没有找到 " + h.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if _, ok := h.installed(); ok {
		if err := h.uninstall(ctx, at); err != nil {
			return err
		}
	}
	if err := h.install(ctx, at, url); err != nil {
		return err
	}
	if got, ok := h.installed(); !ok || got != url {
		return errors.New("装完后没有在 " + h.Name + " 的配置里找到它")
	}
	return nil
}

func Uninstall(ctx context.Context, id string) error {
	h, err := findByID(id)
	if err != nil {
		return err
	}
	return uninstallHarness(ctx, h)
}

func uninstallHarness(ctx context.Context, h Harness) error {
	if _, ok := h.installed(); !ok {
		return nil
	}
	at, _ := h.find()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := h.uninstall(ctx, at); err != nil {
		return err
	}
	if _, ok := h.installed(); ok {
		return errors.New("卸载后它还在 " + h.Name + " 的配置里")
	}
	return nil
}

func InstallAll(ctx context.Context, url string) BatchResult {
	return installAll(ctx, Harnesses(), url)
}

func installAll(ctx context.Context, harnesses []Harness, url string) BatchResult {
	res := BatchResult{Changed: []string{}, Failed: []ActionFailure{}}
	for _, h := range harnesses {
		st := StatusOf(h, url)
		if !st.Found || (st.Installed && !st.Stale) {
			continue
		}
		if err := installHarness(ctx, h, url); err != nil {
			res.Failed = append(res.Failed, ActionFailure{ID: h.ID, Name: h.Name, Error: err.Error()})
			continue
		}
		res.Changed = append(res.Changed, h.Name)
	}
	return res
}

func UninstallAll(ctx context.Context) BatchResult {
	return uninstallAll(ctx, Harnesses())
}

func uninstallAll(ctx context.Context, harnesses []Harness) BatchResult {
	res := BatchResult{Changed: []string{}, Failed: []ActionFailure{}}
	for _, h := range harnesses {
		if _, ok := h.installed(); !ok {
			continue
		}
		if err := uninstallHarness(ctx, h); err != nil {
			res.Failed = append(res.Failed, ActionFailure{ID: h.ID, Name: h.Name, Error: err.Error()})
			continue
		}
		res.Changed = append(res.Changed, h.Name)
	}
	return res
}

func findByID(id string) (Harness, error) {
	for _, h := range Harnesses() {
		if h.ID == id {
			return h, nil
		}
	}
	return Harness{}, errors.New("unknown harness: " + id)
}

func claude() Harness {
	config := func() string {
		if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
			return filepath.Join(dir, ".claude.json")
		}
		return filepath.Join(home(), ".claude.json")
	}
	return Harness{
		ID: "claude-desktop", Name: "Claude Desktop", About: "装进 claude 命令的用户级 MCP 服务，Claude Desktop 的 Code 和 Claude Code 都能用",
		find: func() (string, bool) { return findBin("claude") },
		installed: func() (string, bool) {
			var doc struct {
				Servers map[string]struct {
					URL string `json:"url"`
				} `json:"mcpServers"`
			}
			raw, err := os.ReadFile(config())
			if err != nil || json.Unmarshal(raw, &doc) != nil {
				return "", false
			}
			s, ok := doc.Servers[ServerName]
			return s.URL, ok
		},
		install: func(ctx context.Context, bin, url string) error {
			return run(ctx, bin, "mcp", "add", "--transport", "http", "--scope", "user", ServerName, url)
		},
		uninstall: func(ctx context.Context, bin string) error {
			if bin == "" {
				return jsonMCPWrite(config(), "url", "")
			}
			return run(ctx, bin, "mcp", "remove", "--scope", "user", ServerName)
		},
	}
}

func claudeApp() Harness {
	config := func() string {
		if p := os.Getenv("CLAUDE_DESKTOP_CONFIG"); p != "" {
			return p
		}
		switch runtime.GOOS {
		case "darwin":
			return filepath.Join(home(), "Library", "Application Support", "Claude", "claude_desktop_config.json")
		case "windows":
			return filepath.Join(os.Getenv("APPDATA"), "Claude", "claude_desktop_config.json")
		default:
			return filepath.Join(home(), ".config", "Claude", "claude_desktop_config.json")
		}
	}
	return Harness{
		ID:    "claude-app",
		Name:  "Claude Desktop 应用配置",
		About: "写进 claude_desktop_config.json，Claude Desktop 对话页可用，重开后生效",
		find: func() (string, bool) {
			p := config()
			if os.Getenv("CLAUDE_DESKTOP_CONFIG") != "" {
				if st, err := os.Stat(p); err == nil && !st.IsDir() {
					return p, true
				}
				return p, dirExists(filepath.Dir(p))
			}
			if dirExists(filepath.Dir(p)) {
				return p, true
			}
			if runtime.GOOS == "darwin" && dirExists("/Applications/Claude.app", filepath.Join(home(), "Applications", "Claude.app")) {
				return p, true
			}
			return p, false
		},
		installed: func() (string, bool) { return jsonMCPRead(config(), "url") },
		install: func(_ context.Context, path, url string) error {
			return jsonMCPWrite(path, "url", url)
		},
		uninstall: func(_ context.Context, path string) error {
			return jsonMCPWrite(path, "url", "")
		},
	}
}

func cursor() Harness {
	config := func() string {
		if dir := os.Getenv("CURSOR_CONFIG_DIR"); dir != "" {
			return filepath.Join(dir, "mcp.json")
		}
		return filepath.Join(home(), ".cursor", "mcp.json")
	}
	return Harness{
		ID:    "cursor",
		Name:  "Cursor",
		About: "写进 ~/.cursor/mcp.json，Cursor 刷新 MCP 或重启后生效",
		find: func() (string, bool) {
			p := config()
			if dir := os.Getenv("CURSOR_CONFIG_DIR"); dir != "" {
				return p, dirExists(dir)
			}
			if dirExists(filepath.Dir(p)) {
				return p, true
			}
			if _, ok := findBin("cursor"); ok {
				return p, true
			}
			if runtime.GOOS == "darwin" && dirExists("/Applications/Cursor.app", filepath.Join(home(), "Applications", "Cursor.app")) {
				return p, true
			}
			return p, false
		},
		installed: func() (string, bool) { return jsonMCPRead(config(), "url") },
		install: func(_ context.Context, path, url string) error {
			return jsonMCPWrite(path, "url", url)
		},
		uninstall: func(_ context.Context, path string) error {
			return jsonMCPWrite(path, "url", "")
		},
	}
}

func windsurf() Harness {
	config := func() string {
		if dir := os.Getenv("WINDSURF_CONFIG_DIR"); dir != "" {
			return filepath.Join(dir, "mcp_config.json")
		}
		return filepath.Join(home(), ".codeium", "windsurf", "mcp_config.json")
	}
	return Harness{
		ID:    "windsurf",
		Name:  "Windsurf",
		About: "写进 ~/.codeium/windsurf/mcp_config.json，Windsurf 刷新 MCP 后生效",
		find: func() (string, bool) {
			p := config()
			if dir := os.Getenv("WINDSURF_CONFIG_DIR"); dir != "" {
				return p, dirExists(dir)
			}
			if dirExists(filepath.Dir(p)) {
				return p, true
			}
			if _, ok := findBin("windsurf"); ok {
				return p, true
			}
			if runtime.GOOS == "darwin" && dirExists("/Applications/Windsurf.app", filepath.Join(home(), "Applications", "Windsurf.app")) {
				return p, true
			}
			return p, false
		},
		installed: func() (string, bool) { return jsonMCPRead(config(), "serverUrl", "url") },
		install: func(_ context.Context, path, url string) error {
			return jsonMCPWrite(path, "serverUrl", url)
		},
		uninstall: func(_ context.Context, path string) error {
			return jsonMCPWrite(path, "serverUrl", "")
		},
	}
}

func antigravity() Harness {
	config := func() string {
		if dir := os.Getenv("ANTIGRAVITY_CONFIG_DIR"); dir != "" {
			return filepath.Join(dir, "mcp_config.json")
		}
		return filepath.Join(home(), ".gemini", "config", "mcp_config.json")
	}
	return Harness{
		ID:    "antigravity",
		Name:  "Antigravity",
		About: "写进 ~/.gemini/config/mcp_config.json，Antigravity 应用、CLI 与 IDE 扩展共用，刷新或重开后生效",
		find: func() (string, bool) {
			p := config()
			if dir := os.Getenv("ANTIGRAVITY_CONFIG_DIR"); dir != "" {
				return p, dirExists(dir)
			}
			gemini := filepath.Join(home(), ".gemini")
			if dirExists(filepath.Dir(p), filepath.Join(gemini, "antigravity"), filepath.Join(gemini, "antigravity-cli"), filepath.Join(gemini, "antigravity-ide")) {
				return p, true
			}
			if _, ok := findBin("agy"); ok {
				return p, true
			}
			if runtime.GOOS == "windows" {
				var winBins []string
				if local := os.Getenv("LOCALAPPDATA"); local != "" {
					winBins = append(winBins, filepath.Join(local, "agy", "bin", "agy.exe"))
				}
				winBins = append(winBins, filepath.Join(home(), ".local", "bin", "agy.exe"))
				if _, ok := firstFile(winBins...); ok {
					return p, true
				}
			}
			if runtime.GOOS == "darwin" && dirExists("/Applications/Antigravity.app", filepath.Join(home(), "Applications", "Antigravity.app")) {
				return p, true
			}
			return p, false
		},
		installed: func() (string, bool) { return jsonMCPRead(config(), "serverUrl", "url") },
		install: func(_ context.Context, path, url string) error {
			return jsonMCPWrite(path, "serverUrl", url)
		},
		uninstall: func(_ context.Context, path string) error {
			return jsonMCPWrite(path, "serverUrl", "")
		},
	}
}

func jsonMCPRead(path string, urlKeys ...string) (string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&doc) != nil {
		return "", false
	}
	servers, _ := doc["mcpServers"].(map[string]any)
	entry, ok := servers[ServerName].(map[string]any)
	if !ok {
		return "", false
	}
	for _, k := range urlKeys {
		if u, _ := entry[k].(string); u != "" {
			return u, true
		}
	}
	return "", true
}

func jsonMCPWrite(path, urlKey, url string) error {
	doc := map[string]any{}
	if raw, err := os.ReadFile(path); err == nil {
		if strings.TrimSpace(string(raw)) != "" {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(&doc); err != nil {
				return fmt.Errorf("配置文件 %s 不是合法的 JSON：%w", filepath.Base(path), err)
			}
			if doc == nil {
				doc = map[string]any{}
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		servers = map[string]any{}
	}
	if url == "" {
		delete(servers, ServerName)
		if _, had := doc["mcpServers"]; had {
			doc["mcpServers"] = servers
		}
	} else {
		servers[ServerName] = map[string]any{urlKey: url}
		doc["mcpServers"] = servers
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeKeeping(path, string(out))
}

func dirExists(paths ...string) bool {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

func codex() Harness {
	config := func() string {
		if dir := os.Getenv("CODEX_HOME"); dir != "" {
			return filepath.Join(dir, "config.toml")
		}
		return filepath.Join(home(), ".codex", "config.toml")
	}
	read := func() string {
		raw, _ := os.ReadFile(config())
		return string(raw)
	}
	return Harness{
		ID: "chatgpt-desktop", Name: "ChatGPT Desktop", About: "写进 ~/.codex/config.toml，ChatGPT Desktop 的 Codex 和 codex 命令都能用",
		find: func() (string, bool) {
			if st, err := os.Stat(filepath.Dir(config())); err == nil && st.IsDir() {
				return config(), true
			}
			if _, ok := findBin("codex"); ok {
				return config(), true
			}
			_, ok := firstFile("/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
				filepath.Join(home(), "Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex"))
			return config(), ok
		},
		installed: func() (string, bool) {
			_, url, ok := tomlCut(read(), "mcp_servers."+ServerName)
			return url, ok
		},
		install: func(_ context.Context, path, url string) error {
			doc, _, _ := tomlCut(read(), "mcp_servers."+ServerName)
			if doc != "" && !strings.HasSuffix(doc, "\n") {
				doc += "\n"
			}
			if doc != "" {
				doc += "\n"
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return writeKeeping(path, doc+"[mcp_servers."+ServerName+"]\nurl = "+strconv.Quote(url)+"\n")
		},
		uninstall: func(_ context.Context, path string) error {
			doc, _, _ := tomlCut(read(), "mcp_servers."+ServerName)
			return writeKeeping(path, doc)
		},
	}
}

func tomlCut(doc, table string) (rest, url string, found bool) {
	lines := strings.Split(doc, "\n")
	var out, blank []string
	in := false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			name := strings.ReplaceAll(strings.Trim(t, "[] \t"), `"`, "")
			in = name == table || strings.HasPrefix(name, table+".")
			if in && name == table {
				found = true
				if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" {
					out = out[:n-1]
				}
			}
			if !in {
				out = append(out, blank...)
			}
			blank = nil
		}
		switch {
		case !in:
			out = append(out, line)
		case t == "":
			blank = append(blank, line)
		default:
			if key, value, ok := strings.Cut(t, "="); ok && strings.TrimSpace(key) == "url" {
				url = strings.Trim(strings.TrimSpace(value), `"'`)
			}
		}
	}
	out = append(out, blank...)
	if !found {
		return doc, "", false
	}
	rest = strings.Join(out, "\n")
	if strings.HasSuffix(doc, "\n") && rest != "" && !strings.HasSuffix(rest, "\n") {
		rest += "\n"
	}
	return rest, url, true
}

const dshEntry = "cat-mcp"

var dshID = regexp.MustCompile(`^\s+(-\s+)?id:\s*["']?` + dshEntry + `["']?\s*$`)

func dsh() Harness {
	patches := func() []string {
		root := os.Getenv("DSH_HOME")
		if root == "" {
			root = filepath.Join(home(), ".dsh")
		}
		list, _ := filepath.Glob(filepath.Join(root, "profiles", "*", "cordis.patch.yml"))
		return list
	}
	return Harness{
		ID: "deepseek-harness", Name: "DeepSeek Harness", About: "写进 DeepSeek Harness 每个档案（桌面、网页、headless…）的补丁文件，重开后生效",
		find: func() (string, bool) {
			list := patches()
			if len(list) == 0 {
				return "", false
			}
			return filepath.Dir(filepath.Dir(list[0])), true
		},
		installed: func() (string, bool) {
			url, found := "", false
			for _, p := range patches() {
				raw, err := os.ReadFile(p)
				if err != nil {
					continue
				}
				if _, u, ok := dshCut(string(raw)); ok {
					url, found = u, true
				}
			}
			return url, found
		},
		install: func(_ context.Context, _, url string) error {
			block := "- insert: # cat: added by Cat; uninstall it there, under 设置\n" +
				"    - id: " + dshEntry + "\n" +
				"      name: \"@deepseek-ai/dsh-mcp-client\"\n" +
				"      config:\n" +
				"        serverName: \"" + ServerName + "\"\n" +
				"        transport: \"streamable-http\"\n" +
				"        url: " + strconv.Quote(url) + "\n"
			for _, p := range patches() {
				raw, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				doc, _, _ := dshCut(string(raw))
				if doc != "" && !strings.HasSuffix(doc, "\n") {
					doc += "\n"
				}
				if err := writeKeeping(p, doc+block); err != nil {
					return err
				}
			}
			return nil
		},
		uninstall: func(context.Context, string) error {
			for _, p := range patches() {
				raw, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				if doc, _, ok := dshCut(string(raw)); ok {
					if err := writeKeeping(p, doc); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}
}

func dshCut(doc string) (rest, url string, found bool) {
	lines := strings.Split(doc, "\n")
	at := slices.IndexFunc(lines, dshID.MatchString)
	if at < 0 {
		return doc, "", false
	}
	top := func(line string) bool { return line != "" && line[0] != ' ' && line[0] != '\t' }
	from, to := at, at+1
	for from > 0 && !top(lines[from]) {
		from--
	}
	for to < len(lines) && !top(lines[to]) {
		to++
	}
	for to > at+1 && strings.TrimSpace(lines[to-1]) == "" {
		to--
	}
	for _, line := range lines[from:to] {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && key == "url" {
			url = strings.Trim(strings.TrimSpace(value), `"'`)
		}
	}
	return strings.Join(slices.Concat(lines[:from], lines[to:]), "\n"), url, true
}

func writeKeeping(path, content string) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp := path + ".cat-tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func moreDirs() []string {
	h := home()
	return []string{filepath.Join(h, ".local", "bin"), filepath.Join(h, ".claude", "local"), filepath.Join(h, ".bun", "bin"),
		filepath.Join(h, ".npm-global", "bin"), "/opt/homebrew/bin", "/usr/local/bin"}
}

func findBin(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	dirs := moreDirs()
	if runtime.GOOS == "windows" {
		dirs = append(dirs, filepath.Join(os.Getenv("APPDATA"), "npm"))
		name += ".cmd"
	}
	var paths []string
	for _, d := range dirs {
		paths = append(paths, filepath.Join(d, name))
	}
	return firstFile(paths...)
}

func firstFile(paths ...string) (string, bool) {
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	return "", false
}

func run(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	env := os.Environ()
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = kv + string(os.PathListSeparator) + strings.Join(moreDirs(), string(os.PathListSeparator))
		}
	}
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("超时了")
		}
		said := strings.TrimSpace(out.String())
		if len(said) > 400 {
			said = said[len(said)-400:]
		}
		return fmt.Errorf("%s %s 失败：%v %s", filepath.Base(bin), strings.Join(args[:2], " "), err, said)
	}
	return nil
}
