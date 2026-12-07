// Package update keeps the app itself current: it reads a manifest that names
// the latest version and, per kind of package and platform, an archive with
// its SHA-256; downloads and unpacks a newer one in the background; and, when
// told to, puts its files in place of the running ones and has the app start
// again.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dounx/cat/core/pluginhost"
)

// Release channels.
const (
	ChannelLatest  = "latest" // newest commit on main (default)
	ChannelStable  = "stable" // newest v* tag release
	DefaultChannel = ChannelLatest
)

// LatestURL is the rolling manifest built from the newest commit on main.
const LatestURL = "https://github.com/Dounx/cat/releases/download/main-latest/update.json"

// StableURL is the manifest of the latest tagged release.
const StableURL = "https://github.com/Dounx/cat/releases/latest/download/update.json"

// DefaultURL is the manifest URL for the default release channel.
const DefaultURL = LatestURL

// NormalizeChannel validates and normalizes a release channel name.
// Empty input selects DefaultChannel.
func NormalizeChannel(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ChannelLatest:
		return ChannelLatest, nil
	case ChannelStable:
		return ChannelStable, nil
	default:
		return "", fmt.Errorf("更新通道只能是 %s（最新版）或 %s（稳定版）", ChannelLatest, ChannelStable)
	}
}

// ChannelURL returns the manifest URL for the given release channel.
func ChannelURL(channel string) string {
	if strings.EqualFold(strings.TrimSpace(channel), ChannelStable) {
		return StableURL
	}
	return LatestURL
}

// Dev is the version of a build that was not given one. Such a build is run
// from a source tree, and never updates itself.
const Dev = "dev"

// The kinds of package: the desktop app, and catd with the plugins.
const (
	Desktop = "desktop"
	Catd    = "catd"
)

// Manifest is update.json, written when a release is published.
type Manifest struct {
	Version string `json:"version"`
	Channel string `json:"channel,omitempty"`
	// Notes is the page that says what changed.
	Notes string `json:"notes,omitempty"`
	// Packages maps a kind, then "os/arch", to the archive for it. The
	// archive holds one directory, laid out as the installed app is.
	Packages map[string]map[string]pluginhost.Artifact `json:"packages"`
}

// What an updater is doing.
const (
	Off         = "off"         // this build does not update
	Current     = "current"     // nothing newer is known
	Downloading = "downloading" // fetching Latest
	Ready       = "ready"       // Latest is unpacked: Apply installs it
	Manual      = "manual"      // Latest exists, and cannot be installed from here
	Failed      = "failed"      // the last check went wrong
	Restarting  = "restarting"  // Latest is in place, and the app is starting again
)

type Status struct {
	Version string `json:"version"` // what is running
	State   string `json:"state"`
	// Channel is the active release channel ("latest" or "stable"), empty
	// when a custom manifest URL is configured directly.
	Channel       string `json:"channel,omitempty"`
	ChannelLocked bool   `json:"channel_locked,omitempty"`
	Latest        string `json:"latest,omitempty"`
	Notes         string `json:"notes,omitempty"`
	// Reason says why, for Manual and Failed.
	Reason string `json:"reason,omitempty"`
	// Done and Total are the bytes of a download; Total is -1 when unknown.
	Done      int64  `json:"done,omitempty"`
	Total     int64  `json:"total,omitempty"`
	CheckedAt string `json:"checked_at,omitempty"`
}

type Updater struct {
	// Exe is the running executable, as it was found at start: once its file
	// has been replaced the system no longer tells.
	Exe    string
	Client *http.Client
	// ChannelURLs overrides the manifest URL per channel (used in tests).
	ChannelURLs map[string]string
	// Changed is told every new status.
	Changed func(Status)
	// Restart starts the app again from Exe. Without it an installed update
	// waits for the next start.
	Restart func()

	customURL, kind, dir string
	root, rel            string

	busy        sync.Mutex // one check or install at a time
	mu          sync.Mutex
	channel     string
	locked      bool
	gen         uint64
	status      Status
	staged      string // the unpacked package, when Ready
	checkCancel context.CancelFunc
}

// New makes the updater of a build of the given version and kind, reading the
// manifest at url ("" for the active channel's URL, "off" for none) and
// keeping downloads in dir.
func New(url, version, kind, dir string) *Updater {
	if version == "" {
		version = Dev
	}
	u := &Updater{
		kind:    kind,
		dir:     dir,
		channel: DefaultChannel,
		status:  Status{Version: version, State: Off, Channel: DefaultChannel},
	}
	if url == "off" {
		u.locked = true
		u.status.ChannelLocked = true
	} else if url != "" {
		u.customURL = url
		u.channel = ""
		u.locked = true
		u.status.Channel = ""
		u.status.ChannelLocked = true
	}
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil || version == Dev || url == "off" {
		return u
	}
	u.Exe = exe
	u.root, u.rel = layout(exe)
	u.status.State = Current
	u.sweep()
	return u
}

// ConfigureChannel sets the initial channel and whether it is locked by startup
// flags/environment. It is a no-op when an explicit manifest URL was passed.
func (u *Updater) ConfigureChannel(channel string, locked bool) error {
	norm, err := NormalizeChannel(channel)
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.customURL != "" {
		return nil
	}
	u.channel = norm
	u.locked = locked
	u.gen++
	u.status.Channel = norm
	u.status.ChannelLocked = locked
	return nil
}

// SetChannel switches the active release channel unless locked by startup
// flags or a custom manifest URL. Any staged update from the previous channel
// is discarded and an in-flight check is cancelled.
func (u *Updater) SetChannel(channel string) error {
	norm, err := NormalizeChannel(channel)
	if err != nil {
		return err
	}
	u.mu.Lock()
	if u.locked || u.customURL != "" {
		u.mu.Unlock()
		return errors.New("更新通道已由启动参数固定")
	}
	if u.channel == norm {
		u.mu.Unlock()
		return nil
	}
	u.channel = norm
	u.gen++
	u.status.Channel = norm
	if u.status.State != Off && u.status.State != Restarting {
		u.staged = ""
		u.status.State = Current
		u.status.Latest = ""
		u.status.Notes = ""
		u.status.Reason = ""
		u.status.Done = 0
		u.status.Total = 0
	}
	s := u.status
	changed := u.Changed
	cancel := u.checkCancel
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if changed != nil {
		changed(s)
	}
	return nil
}

func (u *Updater) manifestTarget() (gen uint64, url, channel string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.customURL != "" {
		return u.gen, u.customURL, ""
	}
	ch := u.channel
	if ch == "" {
		ch = DefaultChannel
	}
	if u.ChannelURLs != nil {
		if override := u.ChannelURLs[ch]; override != "" {
			return u.gen, override, ch
		}
	}
	return u.gen, ChannelURL(ch), ch
}

func (u *Updater) genMatches(want uint64) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.gen == want
}

func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

func (u *Updater) setIfGen(gen uint64, fn func(s *Status)) (Status, bool) {
	u.mu.Lock()
	if u.gen != gen {
		s := u.status
		u.mu.Unlock()
		return s, false
	}
	fn(&u.status)
	s := u.status
	changed := u.Changed
	u.mu.Unlock()
	if changed != nil {
		changed(s)
	}
	return s, true
}

func (u *Updater) finishStagedIfGen(gen uint64, staged string) (Status, bool) {
	u.mu.Lock()
	if u.gen != gen {
		s := u.status
		u.mu.Unlock()
		return s, false
	}
	u.staged = staged
	u.status.State = Ready
	u.status.Done = 0
	u.status.Total = 0
	s := u.status
	changed := u.Changed
	u.mu.Unlock()
	if changed != nil {
		changed(s)
	}
	return s, true
}

func (u *Updater) set(fn func(s *Status)) Status {
	u.mu.Lock()
	fn(&u.status)
	s := u.status
	changed := u.Changed
	u.mu.Unlock()
	if changed != nil {
		changed(s)
	}
	return s
}

// Run checks shortly after start, then a few times a day, until ctx is done.
func (u *Updater) Run(ctx context.Context) {
	if u.Status().State == Off {
		return
	}
	wait := 10 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		u.Check(ctx)
		wait = 6 * time.Hour
	}
}

// Check reads the manifest and, when it names a newer version that can be
// installed here, downloads and unpacks it.
func (u *Updater) Check(ctx context.Context) Status {
	u.busy.Lock()
	defer u.busy.Unlock()
	was := u.Status()
	if was.State == Off || was.State == Restarting {
		return was
	}
	gen, targetURL, targetCh := u.manifestTarget()
	checkCtx, cancel := context.WithCancel(ctx)
	u.mu.Lock()
	u.checkCancel = cancel
	u.mu.Unlock()
	defer func() {
		cancel()
		u.mu.Lock()
		u.checkCancel = nil
		u.mu.Unlock()
	}()

	m, err := u.fetch(checkCtx, targetURL)
	if !u.genMatches(gen) {
		return u.Status()
	}
	if err != nil {
		// What is already unpacked stays ready to install.
		if was.State == Ready {
			return was
		}
		s, _ := u.setIfGen(gen, func(s *Status) { s.State, s.Reason = Failed, err.Error() })
		return s
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if !Newer(m.Version, was.Version) {
		s, ok := u.setIfGen(gen, func(s *Status) {
			u.staged = ""
			*s = Status{
				Version:       s.Version,
				Channel:       s.Channel,
				ChannelLocked: s.ChannelLocked,
				State:         Current,
				CheckedAt:     now,
			}
		})
		if ok {
			_ = os.RemoveAll(filepath.Join(u.dir, "app"))
		}
		return s
	}
	found := Status{
		Version:       was.Version,
		Channel:       targetCh,
		ChannelLocked: was.ChannelLocked,
		Latest:        m.Version,
		Notes:         m.Notes,
		CheckedAt:     now,
	}
	if was.State == Ready && was.Latest == m.Version {
		return was
	}
	art, ok := m.Packages[u.kind][runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		found.State, found.Reason = Manual, "这一版没有给这个系统的安装包"
		s, _ := u.setIfGen(gen, func(s *Status) { *s = found })
		return s
	}
	if !writable(u.root) {
		found.State, found.Reason = Manual, "Cat 装在 "+u.root+"，这里改不了它的文件"
		s, _ := u.setIfGen(gen, func(s *Status) { *s = found })
		return s
	}
	found.State = Downloading
	if s, ok := u.setIfGen(gen, func(s *Status) { *s = found }); !ok {
		return s
	}
	staged, err := u.download(checkCtx, gen, m.Version, art)
	if !u.genMatches(gen) {
		if staged != "" {
			_ = os.RemoveAll(filepath.Join(u.dir, "app"))
		}
		return u.Status()
	}
	if err != nil {
		s, _ := u.setIfGen(gen, func(s *Status) { s.State, s.Reason, s.Done, s.Total = Failed, err.Error(), 0, 0 })
		return s
	}
	s, ok := u.finishStagedIfGen(gen, staged)
	if !ok {
		_ = os.RemoveAll(filepath.Join(u.dir, "app"))
	}
	return s
}

func (u *Updater) fetch(ctx context.Context, manifestURL string) (*Manifest, error) {
	var raw []byte
	if path, ok := strings.CutPrefix(manifestURL, "file://"); ok {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		raw = b
	} else {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "GET", manifestURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "cat-event-hub")
		client := u.Client
		if client == nil {
			client = http.DefaultClient
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("无法检查更新：%w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("无法检查更新：HTTP %d", resp.StatusCode)
		}
		if raw, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20)); err != nil {
			return nil, err
		}
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("更新信息格式错误：%w", err)
	}
	if _, ok := parse(m.Version); !ok {
		return nil, fmt.Errorf("更新信息里的版本号 %q 读不懂", m.Version)
	}
	return &m, nil
}

// download fetches, verifies and unpacks the archive, and returns the
// directory in it that is laid out as the installed app is.
func (u *Updater) download(ctx context.Context, gen uint64, version string, art pluginhost.Artifact) (string, error) {
	deps := &pluginhost.Deps{Dir: u.dir, Client: u.Client}
	dep := pluginhost.Dependency{Name: u.kind, Version: version, Platforms: map[string]pluginhost.Artifact{"any": art}}
	if !deps.Installed("app", dep) {
		// Whatever an earlier version left behind.
		_ = os.RemoveAll(filepath.Join(u.dir, "app"))
	}
	var last time.Time
	dest, err := deps.Install(ctx, "app", dep, func(done, total int64) {
		if time.Since(last) < 200*time.Millisecond && done != total {
			return
		}
		last = time.Now()
		u.setIfGen(gen, func(s *Status) { s.Done, s.Total = done, total })
	})
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if st, err := os.Stat(filepath.Join(dest, e.Name(), u.rel)); err == nil && st.Mode().IsRegular() {
			return filepath.Join(dest, e.Name()), nil
		}
	}
	_ = os.RemoveAll(dest)
	return "", fmt.Errorf("下载的安装包里没有 %s，和装在这里的不是同一种", filepath.ToSlash(u.rel))
}

// Apply puts the downloaded version's files in place of the installed ones,
// then has the app start again.
func (u *Updater) Apply() error {
	u.busy.Lock()
	defer u.busy.Unlock()
	u.mu.Lock()
	state, staged := u.status.State, u.staged
	u.mu.Unlock()
	if state != Ready {
		return errors.New("没有下载好的更新")
	}
	left, err := merge(staged, u.root)
	if len(left) > 0 {
		_ = os.WriteFile(u.leftovers(), []byte(strings.Join(left, "\n")+"\n"), 0o600)
	}
	if err != nil {
		return fmt.Errorf("安装更新失败：%w", err)
	}
	seal(u.root)
	u.set(func(s *Status) { s.State = Restarting })
	if u.Restart != nil {
		// After the caller has been answered.
		go func() {
			time.Sleep(300 * time.Millisecond)
			u.Restart()
		}()
	}
	return nil
}

func (u *Updater) leftovers() string { return filepath.Join(u.dir, "leftovers") }

// sweep removes the files an update set aside and could not remove while
// they were in use (a running executable, on Windows).
func (u *Updater) sweep() {
	raw, err := os.ReadFile(u.leftovers())
	if err != nil {
		return
	}
	for _, path := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasSuffix(path, oldSuffix) {
			_ = os.Remove(path)
		}
	}
	_ = os.Remove(u.leftovers())
}

// seal signs a macOS bundle again, ad hoc as the release was. The signature
// of what is not a program in it (a plugin's manifest) is kept in extended
// attributes, which an archive unpacked here does not carry: without this the
// bundle is left with a broken seal. It still runs when this fails.
func seal(root string) {
	if runtime.GOOS != "darwin" || !strings.HasSuffix(root, ".app") {
		return
	}
	if out, err := exec.Command("codesign", "--force", "--deep", "--sign", "-", root).CombinedOutput(); err != nil {
		slog.Warn("signing the updated app", "err", err, "output", strings.TrimSpace(string(out)))
	}
}

// layout tells where an installed app starts and where its executable is in
// it: a macOS bundle, or else the directory the executable is in.
func layout(exe string) (root, rel string) {
	dir := filepath.Dir(exe)
	if bundle := filepath.Dir(filepath.Dir(dir)); strings.HasSuffix(bundle, ".app") &&
		filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		return bundle, filepath.Join("Contents", "MacOS", filepath.Base(exe))
	}
	return dir, filepath.Base(exe)
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".cat-update-*")
	if err != nil {
		return false
	}
	f.Close()
	return os.Remove(f.Name()) == nil
}

const (
	newSuffix = ".cat-new"
	oldSuffix = ".cat-old"
)

// merge puts every file under src at the same place under dest. Files that
// are only in dest are left alone: plugins added beside the app, and whatever
// else shares its directory. All of the new files are written out beside the
// ones they replace before any is swapped in, so that running out of space
// or of permission leaves the installed version whole. A replaced file is
// renamed aside first, which works on one that is running, and then removed;
// the ones that could not be removed are returned.
func merge(src, dest string) (left []string, err error) {
	var files []string
	defer func() {
		for _, rel := range files {
			_ = os.Remove(filepath.Join(dest, rel) + newSuffix)
		}
	}()
	err = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dest, rel), 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		// "._name" is what macOS's tar makes of a file's extended attributes.
		if !info.Mode().IsRegular() || strings.HasPrefix(d.Name(), "._") {
			return nil
		}
		files = append(files, rel)
		return copyFile(path, filepath.Join(dest, rel)+newSuffix, info.Mode().Perm())
	})
	if err != nil {
		return nil, err
	}
	for _, rel := range files {
		to := filepath.Join(dest, rel)
		old := to + oldSuffix
		_ = os.Remove(old)
		had := os.Rename(to, old) == nil
		if err := os.Rename(to+newSuffix, to); err != nil {
			if had {
				_ = os.Rename(old, to)
			}
			return left, err
		}
		if had && os.Remove(old) != nil {
			left = append(left, old)
		}
	}
	return left, nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	// The mode asked for, whatever the umask made of it.
	if err := out.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		out.Close()
		return err
	}
	return out.Close()
}

// Newer reports whether version a is later than b. Versions are numbers
// separated by dots, with or without a leading "v", optionally followed by a
// main-channel build suffix "-main.<count>.<sha>" (which ranks ahead of the
// same numeric base tag, and behind any higher numeric tag). One that cannot
// be read is never newer, and anything is newer than one that cannot be read.
func Newer(a, b string) bool {
	x, ok := parse(a)
	if !ok {
		return false
	}
	y, ok := parse(b)
	if !ok {
		return true
	}
	for i := 0; i < len(x.nums) || i < len(y.nums); i++ {
		var p, q int
		if i < len(x.nums) {
			p = x.nums[i]
		}
		if i < len(y.nums) {
			q = y.nums[i]
		}
		if p != q {
			return p > q
		}
	}
	return x.mainN > y.mainN
}

type parsedVersion struct {
	nums  []int
	mainN int
}

func parse(v string) (parsedVersion, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	var suffix string
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		suffix = v[i+1:]
		v = v[:i]
	}
	if v == "" {
		return parsedVersion{}, false
	}
	var out []int
	for _, part := range strings.Split(v, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return parsedVersion{}, false
		}
		out = append(out, n)
	}
	var mainN int
	if rest, ok := strings.CutPrefix(suffix, "main."); ok {
		numStr := rest
		if dot := strings.IndexByte(rest, '.'); dot >= 0 {
			numStr = rest[:dot]
		}
		n, err := strconv.Atoi(numStr)
		if err != nil || n < 0 {
			return parsedVersion{}, false
		}
		mainN = n
	}
	return parsedVersion{nums: out, mainN: mainN}, true
}
