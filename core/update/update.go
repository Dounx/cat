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

const (
	ChannelLatest  = "latest"
	ChannelStable  = "stable"
	DefaultChannel = ChannelLatest
)

const LatestURL = "https://github.com/Dounx/cat/releases/download/main-latest/update.json"

const StableURL = "https://github.com/Dounx/cat/releases/latest/download/update.json"

const DefaultURL = LatestURL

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

func ChannelURL(channel string) string {
	if strings.EqualFold(strings.TrimSpace(channel), ChannelStable) {
		return StableURL
	}
	return LatestURL
}

const Dev = "dev"

const (
	Desktop = "desktop"
	Catd    = "catd"
)

type Manifest struct {
	Version  string                                    `json:"version"`
	Channel  string                                    `json:"channel,omitempty"`
	Notes    string                                    `json:"notes,omitempty"`
	Packages map[string]map[string]pluginhost.Artifact `json:"packages"`
}

const (
	Off         = "off"
	Current     = "current"
	Downloading = "downloading"
	Ready       = "ready"
	Manual      = "manual"
	Failed      = "failed"
	Restarting  = "restarting"
)

type Status struct {
	Version       string `json:"version"`
	State         string `json:"state"`
	Checking      bool   `json:"checking,omitempty"`
	Channel       string `json:"channel,omitempty"`
	ChannelLocked bool   `json:"channel_locked,omitempty"`
	AutoCheck     bool   `json:"auto_check"`
	AutoRestart   bool   `json:"auto_restart"`
	Latest        string `json:"latest,omitempty"`
	Notes         string `json:"notes,omitempty"`
	Reason        string `json:"reason,omitempty"`
	Done          int64  `json:"done,omitempty"`
	Total         int64  `json:"total,omitempty"`
	CheckedAt     string `json:"checked_at,omitempty"`
}

type checkWait struct {
	done      chan struct{}
	gen       uint64
	status    Status
	completed bool
}

type Updater struct {
	Exe            string
	Client         *http.Client
	ChannelURLs    map[string]string
	Changed        func(Status)
	Restart        func()
	CanAutoRestart func() bool

	InitialCheckDelay time.Duration
	CheckInterval     time.Duration
	AutoRestartPoll   time.Duration

	customURL, kind, dir string
	root, rel            string

	busy             sync.Mutex
	mu               sync.Mutex
	channel          string
	locked           bool
	autoCheck        bool
	autoRestart      bool
	gen              uint64
	status           Status
	staged           string
	lastCheckAttempt time.Time
	checkCancel      context.CancelFunc
	inFlight         *checkWait
	wake             chan struct{}
}

func New(url, version, kind, dir string) *Updater {
	if version == "" {
		version = Dev
	}
	u := &Updater{
		kind:        kind,
		dir:         dir,
		channel:     DefaultChannel,
		autoCheck:   true,
		autoRestart: false,
		status: Status{
			Version:     version,
			State:       Off,
			Channel:     DefaultChannel,
			AutoCheck:   true,
			AutoRestart: false,
		},
		wake: make(chan struct{}, 1),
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

func (u *Updater) ConfigureAuto(autoCheck, autoRestart bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.autoCheck = autoCheck
	u.autoRestart = autoRestart
	u.status.AutoCheck = autoCheck
	u.status.AutoRestart = autoRestart
}

func (u *Updater) SetAutoCheck(enabled bool) Status {
	u.mu.Lock()
	if u.autoCheck == enabled {
		s := u.status
		u.mu.Unlock()
		return s
	}
	u.autoCheck = enabled
	u.status.AutoCheck = enabled
	s := u.status
	changed := u.Changed
	u.mu.Unlock()
	u.signal()
	if changed != nil {
		changed(s)
	}
	return s
}

func (u *Updater) SetAutoRestart(enabled bool) Status {
	u.mu.Lock()
	if u.autoRestart == enabled {
		s := u.status
		u.mu.Unlock()
		return s
	}
	u.autoRestart = enabled
	u.status.AutoRestart = enabled
	s := u.status
	changed := u.Changed
	u.mu.Unlock()
	u.signal()
	if changed != nil {
		changed(s)
	}
	return s
}

func (u *Updater) signal() {
	if u.wake == nil {
		return
	}
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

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
		u.status.Checking = false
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

func (u *Updater) manifestTargetLocked() (gen uint64, url, channel string) {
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
	u.lastCheckAttempt = time.Now()
	u.status.State = Ready
	u.status.Checking = false
	u.status.Done = 0
	u.status.Total = 0
	s := u.status
	changed := u.Changed
	u.mu.Unlock()
	u.signal()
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

func (u *Updater) Run(ctx context.Context) {
	if u.Status().State == Off {
		return
	}
	initialDelay := u.InitialCheckDelay
	if initialDelay <= 0 {
		initialDelay = 10 * time.Second
	}
	checkInterval := u.CheckInterval
	if checkInterval <= 0 {
		checkInterval = 6 * time.Hour
	}
	restartPoll := u.AutoRestartPoll
	if restartPoll <= 0 {
		restartPoll = 2 * time.Second
	}

	firstStartup := true
	var startupTarget time.Time

	for {
		if u.Status().State == Restarting {
			return
		}

		waitingRestart := u.tryAutoRestart()
		if u.Status().State == Restarting {
			return
		}

		u.mu.Lock()
		autoCheck := u.autoCheck
		lastAttempt := u.lastCheckAttempt
		u.mu.Unlock()

		var waitDur time.Duration
		hasTimer := false

		if autoCheck {
			var target time.Time
			if !lastAttempt.IsZero() {
				target = lastAttempt.Add(checkInterval)
			} else if firstStartup {
				if startupTarget.IsZero() {
					startupTarget = time.Now().Add(initialDelay)
				}
				target = startupTarget
			} else {
				target = time.Now()
			}
			rem := time.Until(target)
			if rem <= 0 {
				firstStartup = false
				startupTarget = time.Time{}
				s := u.Check(ctx)
				if ctx.Err() != nil {
					return
				}
				if s.State == Downloading {
					waitDur = restartPoll
					hasTimer = true
				} else {
					u.mu.Lock()
					if u.lastCheckAttempt.IsZero() || !u.lastCheckAttempt.Add(checkInterval).After(time.Now()) {
						u.lastCheckAttempt = time.Now()
					}
					u.mu.Unlock()
					continue
				}
			} else {
				waitDur = rem
				hasTimer = true
			}
		} else {
			firstStartup = false
			startupTarget = time.Time{}
		}

		if waitingRestart && (!hasTimer || restartPoll < waitDur) {
			waitDur = restartPoll
			hasTimer = true
		}

		if !hasTimer {
			select {
			case <-ctx.Done():
				return
			case <-u.wake:
			}
			continue
		}

		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-u.wake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
		}
	}
}

func (u *Updater) Check(ctx context.Context) Status {
	s, _ := u.CheckCompleted(ctx)
	return s
}

func (u *Updater) CheckCompleted(ctx context.Context) (Status, bool) {
	for {
		u.mu.Lock()
		if u.status.State == Off || u.status.State == Restarting || u.status.State == Downloading {
			s := u.status
			u.mu.Unlock()
			return s, true
		}
		if w := u.inFlight; w != nil && w.gen == u.gen {
			u.mu.Unlock()
			select {
			case <-w.done:
				if w.completed {
					return w.status, true
				}
				if !u.genMatches(w.gen) {
					return u.Status(), false
				}
				continue
			case <-ctx.Done():
				return u.Status(), false
			}
		}
		u.mu.Unlock()
		break
	}

	u.busy.Lock()
	defer u.busy.Unlock()

	u.mu.Lock()
	was := u.status
	if was.State == Off || was.State == Restarting || was.State == Downloading {
		u.mu.Unlock()
		return was, true
	}
	gen, targetURL, targetCh := u.manifestTargetLocked()
	wait := &checkWait{done: make(chan struct{}), gen: gen}
	u.inFlight = wait
	checkCtx, cancel := context.WithCancel(ctx)
	u.checkCancel = cancel
	u.status.Checking = true
	startSnap := u.status
	changed := u.Changed
	u.mu.Unlock()

	if changed != nil {
		changed(startSnap)
	}

	var result Status
	var completed bool
	defer func() {
		cancel()
		u.mu.Lock()
		u.checkCancel = nil
		if u.inFlight == wait {
			u.inFlight = nil
		}
		var notify func(Status)
		var snap Status
		if u.gen == gen {
			if u.status.Checking {
				u.status.Checking = false
				snap = u.status
				notify = u.Changed
			}
			if !completed && u.status.State == Downloading {
				autoCheck, autoRestart := u.status.AutoCheck, u.status.AutoRestart
				u.status = was
				u.status.AutoCheck = autoCheck
				u.status.AutoRestart = autoRestart
				u.status.Checking = false
				snap = u.status
				notify = u.Changed
			}
		}
		if !completed {
			result = u.status
		}
		wait.status = result
		wait.completed = completed
		u.mu.Unlock()
		close(wait.done)
		if notify != nil {
			notify(snap)
		}
	}()

	m, err := u.fetch(checkCtx, targetURL)
	if !u.genMatches(gen) || ctx.Err() != nil {
		return u.Status(), false
	}
	if err != nil {
		if was.State == Ready {
			result, completed = u.setIfGen(gen, func(s *Status) {
				u.lastCheckAttempt = time.Now()
				s.Checking = false
			})
			return result, completed
		}
		result, completed = u.setIfGen(gen, func(s *Status) {
			u.lastCheckAttempt = time.Now()
			s.Checking = false
			s.State, s.Reason = Failed, err.Error()
		})
		return result, completed
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if !Newer(m.Version, was.Version) {
		result, completed = u.setIfGen(gen, func(s *Status) {
			u.staged = ""
			u.lastCheckAttempt = time.Now()
			*s = Status{
				Version:       s.Version,
				Channel:       s.Channel,
				ChannelLocked: s.ChannelLocked,
				AutoCheck:     s.AutoCheck,
				AutoRestart:   s.AutoRestart,
				State:         Current,
				CheckedAt:     now,
			}
		})
		if completed {
			_ = os.RemoveAll(filepath.Join(u.dir, "app"))
		}
		return result, completed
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
		result, completed = u.setIfGen(gen, func(s *Status) {
			u.lastCheckAttempt = time.Now()
			s.Checking = false
			s.CheckedAt = now
		})
		return result, completed
	}
	art, ok := m.Packages[u.kind][runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		found.State, found.Reason = Manual, "这一版没有给这个系统的安装包"
		result, completed = u.setIfGen(gen, func(s *Status) {
			u.lastCheckAttempt = time.Now()
			found.AutoCheck = s.AutoCheck
			found.AutoRestart = s.AutoRestart
			*s = found
		})
		return result, completed
	}
	if !writable(u.root) {
		found.State, found.Reason = Manual, "Cat 装在 "+u.root+"，这里改不了它的文件"
		result, completed = u.setIfGen(gen, func(s *Status) {
			u.lastCheckAttempt = time.Now()
			found.AutoCheck = s.AutoCheck
			found.AutoRestart = s.AutoRestart
			*s = found
		})
		return result, completed
	}
	found.State = Downloading
	if s, ok := u.setIfGen(gen, func(s *Status) {
		found.AutoCheck = s.AutoCheck
		found.AutoRestart = s.AutoRestart
		*s = found
	}); !ok {
		return s, false
	}
	staged, err := u.download(checkCtx, gen, m.Version, art)
	if !u.genMatches(gen) || ctx.Err() != nil {
		if staged != "" {
			_ = os.RemoveAll(filepath.Join(u.dir, "app"))
		}
		return u.Status(), false
	}
	if err != nil {
		result, completed = u.setIfGen(gen, func(s *Status) {
			u.lastCheckAttempt = time.Now()
			s.Checking = false
			s.State, s.Reason, s.Done, s.Total = Failed, err.Error(), 0, 0
		})
		return result, completed
	}
	result, completed = u.finishStagedIfGen(gen, staged)
	if !completed {
		_ = os.RemoveAll(filepath.Join(u.dir, "app"))
	}
	return result, completed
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

func (u *Updater) download(ctx context.Context, gen uint64, version string, art pluginhost.Artifact) (string, error) {
	deps := &pluginhost.Deps{Dir: u.dir, Client: u.Client}
	dep := pluginhost.Dependency{Name: u.kind, Version: version, Platforms: map[string]pluginhost.Artifact{"any": art}}
	if !deps.Installed("app", dep) {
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

func (u *Updater) Apply() error {
	u.busy.Lock()
	defer u.busy.Unlock()
	u.mu.Lock()
	state, staged := u.status.State, u.staged
	u.mu.Unlock()
	if state != Ready {
		return errors.New("没有下载好的更新")
	}
	return u.installStaged(staged)
}

func (u *Updater) tryAutoRestart() bool {
	u.mu.Lock()
	should := u.autoRestart && u.status.State == Ready
	u.mu.Unlock()
	if !should {
		return false
	}

	u.busy.Lock()
	defer u.busy.Unlock()

	u.mu.Lock()
	if !u.autoRestart || u.status.State != Ready {
		u.mu.Unlock()
		return false
	}
	can := u.CanAutoRestart
	staged := u.staged
	u.mu.Unlock()

	if can != nil && !can() {
		return true
	}
	if err := u.installStaged(staged); err != nil {
		u.set(func(s *Status) {
			if s.State == Ready {
				s.State = Failed
				s.Reason = err.Error()
			}
		})
	}
	return false
}

func (u *Updater) installStaged(staged string) error {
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
		go func() {
			time.Sleep(300 * time.Millisecond)
			u.Restart()
		}()
	}
	return nil
}

func (u *Updater) leftovers() string { return filepath.Join(u.dir, "leftovers") }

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

func seal(root string) {
	if runtime.GOOS != "darwin" || !strings.HasSuffix(root, ".app") {
		return
	}
	if out, err := exec.Command("codesign", "--force", "--deep", "--sign", "-", root).CombinedOutput(); err != nil {
		slog.Warn("signing the updated app", "err", err, "output", strings.TrimSpace(string(out)))
	}
}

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
	if err := out.Chmod(perm); err != nil && runtime.GOOS != "windows" {
		out.Close()
		return err
	}
	return out.Close()
}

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
