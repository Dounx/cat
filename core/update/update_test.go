package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dounx/cat/core/pluginhost"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true},
		{"v0.2.0", "0.2.0", false},
		{"0.10.0", "0.9.9", true},
		{"1.0", "1.0.0", false},
		{"1.0.1", "1.0", true},
		{"0.1.0", "0.2.0", false},
		{"0.2.0-rc1", "0.1.0", true},
		{"latest", "0.1.0", false},
		{"0.1.0", "dev", true},
		{"0.1.0-main.3.064f425", "0.1.0", true},
		{"0.1.0-main.4.abcdef0", "0.1.0-main.3.064f425", true},
		{"0.1.0-main.3.064f425", "0.1.0-main.3.064f425", false},
		{"0.1.0-main.3.064f425", "0.1.0-main.4.abcdef0", false},
		{"0.1.0", "0.1.0-main.3.064f425", false},
		{"0.2.0", "0.1.0-main.3.064f425", true},
		{"0.1.0-main.0.1111111", "0.1.0", false},
		{"0.1.0", "0.1.0-main.0.1111111", false},
		{"0.1.0-main.bad.1234567", "0.1.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestLayout(t *testing.T) {
	root, rel := layout(filepath.FromSlash("/Applications/Cat.app/Contents/MacOS/Cat"))
	if root != filepath.FromSlash("/Applications/Cat.app") || rel != filepath.FromSlash("Contents/MacOS/Cat") {
		t.Errorf("bundle: %q %q", root, rel)
	}
	root, rel = layout(filepath.FromSlash("/opt/cat/catd"))
	if root != filepath.FromSlash("/opt/cat") || rel != "catd" {
		t.Errorf("directory: %q %q", root, rel)
	}
}

func pack(t *testing.T, top string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range files {
		h := &zip.FileHeader{Name: top + "/" + name, Method: zip.Deflate}
		h.SetMode(0o755)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func installed(t *testing.T, files map[string]string, manifest func(base string) Manifest, archive []byte) (*Updater, string) {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/update.json":
			json.NewEncoder(w).Encode(manifest(srv.URL))
		case "/app.zip":
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u := New(srv.URL+"/update.json", "0.1.0", Catd, t.TempDir())
	if u.Status().State != Current {
		t.Fatalf("a versioned build starts %q", u.Status().State)
	}
	u.Exe, u.root, u.rel = filepath.Join(root, "catd"), root, "catd"
	return u, root
}

func release(version string, archive []byte) func(base string) Manifest {
	sum := sha256.Sum256(archive)
	return func(base string) Manifest {
		return Manifest{Version: version, Notes: "https://example.com/notes", Packages: map[string]map[string]pluginhost.Artifact{
			Catd: {runtime.GOOS + "/" + runtime.GOARCH: {URL: base + "/app.zip", SHA256: hex.EncodeToString(sum[:])}},
		}}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDownloadAndInstall(t *testing.T) {
	archive := pack(t, "cat-v0.2.0", map[string]string{
		"catd":                       "new catd",
		"plugins/rss/plugin.json":    "new manifest",
		"plugins/rss/cat-plugin-rss": "new plugin",
		"plugins/fresh/plugin.json":  "added in 0.2.0",
	})
	u, root := installed(t, map[string]string{
		"catd":                       "old catd",
		"plugins/rss/plugin.json":    "old manifest",
		"plugins/rss/cat-plugin-rss": "old plugin",
		"plugins/mine/plugin.json":   "put here by the user",
		"notes.txt":                  "not the app's",
	}, release("0.2.0", archive), archive)
	var seen []string
	var sawChecking bool
	u.Changed = func(s Status) {
		if s.Checking {
			sawChecking = true
			return
		}
		if len(seen) == 0 || seen[len(seen)-1] != s.State {
			seen = append(seen, s.State)
		}
	}
	restarted := make(chan struct{})
	u.Restart = func() { close(restarted) }

	if err := u.Apply(); err == nil {
		t.Fatal("installed before anything was downloaded")
	}
	s := u.Check(context.Background())
	if s.State != Ready || s.Latest != "0.2.0" || s.Notes == "" {
		t.Fatalf("after check: %+v", s)
	}
	if got := read(t, filepath.Join(root, "catd")); got != "old catd" {
		t.Fatalf("a download alone changed the app: %q", got)
	}
	if s := u.Check(context.Background()); s.State != Ready {
		t.Fatalf("second check: %+v", s)
	}
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	<-restarted
	for name, want := range map[string]string{
		"catd":                       "new catd",
		"plugins/rss/plugin.json":    "new manifest",
		"plugins/rss/cat-plugin-rss": "new plugin",
		"plugins/fresh/plugin.json":  "added in 0.2.0",
		"plugins/mine/plugin.json":   "put here by the user",
		"notes.txt":                  "not the app's",
	} {
		if got := read(t, filepath.Join(root, filepath.FromSlash(name))); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(filepath.Join(root, "catd")); st.Mode().Perm()&0o100 == 0 {
			t.Errorf("the new catd is not executable: %v", st.Mode())
		}
	}
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if ext := filepath.Ext(path); ext == newSuffix || ext == oldSuffix {
			t.Errorf("left behind: %s", path)
		}
		return nil
	})
	if !sawChecking {
		t.Errorf("expected Checking=true notification before download")
	}
	if got, want := seen, []string{Downloading, Ready, Restarting}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("states told: %v, want %v", got, want)
	}
	if s := u.Check(context.Background()); s.State != Restarting {
		t.Errorf("a check while restarting: %+v", s)
	}
}

func TestNothingNewer(t *testing.T) {
	archive := pack(t, "cat", map[string]string{"catd": "same"})
	u, root := installed(t, map[string]string{"catd": "old catd"}, release("0.1.0", archive), archive)
	if s := u.Check(context.Background()); s.State != Current || s.Latest != "" || s.CheckedAt == "" {
		t.Fatalf("%+v", s)
	}
	if got := read(t, filepath.Join(root, "catd")); got != "old catd" {
		t.Fatal(got)
	}
}

func TestRefusesWhatItCannotVerify(t *testing.T) {
	archive := pack(t, "cat", map[string]string{"catd": "new catd"})
	bad := func(base string) Manifest {
		m := release("0.2.0", archive)(base)
		m.Packages[Catd][runtime.GOOS+"/"+runtime.GOARCH] = pluginhost.Artifact{URL: base + "/app.zip", SHA256: hex.EncodeToString(make([]byte, 32))}
		return m
	}
	u, _ := installed(t, map[string]string{"catd": "old catd"}, bad, archive)
	if s := u.Check(context.Background()); s.State != Failed || s.Reason == "" {
		t.Fatalf("%+v", s)
	}
	if err := u.Apply(); err == nil {
		t.Fatal("installed an archive with the wrong checksum")
	}
}

func TestRefusesAnotherKindOfPackage(t *testing.T) {
	archive := pack(t, "Cat", map[string]string{"cat-desktop": "desktop"})
	u, root := installed(t, map[string]string{"catd": "old catd"}, release("0.2.0", archive), archive)
	if s := u.Check(context.Background()); s.State != Failed {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(root, "cat-desktop")); err == nil {
		t.Fatal("the wrong package was installed")
	}
}

func TestNewVersionThatCannotBeInstalledHere(t *testing.T) {
	archive := pack(t, "cat", map[string]string{"catd": "new catd"})
	none := func(base string) Manifest {
		m := release("0.2.0", archive)(base)
		m.Packages = map[string]map[string]pluginhost.Artifact{Catd: {"plan9/386": {}}}
		return m
	}
	u, _ := installed(t, map[string]string{"catd": "old catd"}, none, archive)
	if s := u.Check(context.Background()); s.State != Manual || s.Latest != "0.2.0" || s.Reason == "" {
		t.Fatalf("no package for the platform: %+v", s)
	}

	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		return
	}
	u, root := installed(t, map[string]string{"catd": "old catd"}, release("0.2.0", archive), archive)
	os.Chmod(root, 0o555)
	t.Cleanup(func() { os.Chmod(root, 0o755) })
	if s := u.Check(context.Background()); s.State != Manual || s.Reason == "" {
		t.Fatalf("installed where it cannot write: %+v", s)
	}
}

func TestDevBuildNeverUpdates(t *testing.T) {
	for _, u := range []*Updater{
		New("", Dev, Catd, t.TempDir()),
		New("", "", Catd, t.TempDir()),
		New("off", "0.1.0", Catd, t.TempDir()),
	} {
		if s := u.Check(context.Background()); s.State != Off {
			t.Errorf("%+v", s)
		}
		if err := u.Apply(); err == nil {
			t.Error("a build that does not update installed one")
		}
	}
}

func TestNormalizeChannelAndURLs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"", ChannelLatest, true},
		{"latest", ChannelLatest, true},
		{" LATEST ", ChannelLatest, true},
		{"stable", ChannelStable, true},
		{"Stable", ChannelStable, true},
		{"beta", "", false},
	} {
		got, err := NormalizeChannel(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("NormalizeChannel(%q) = (%q, %v), want (%q, ok=%v)", c.in, got, err, c.want, c.ok)
		}
	}
	if ChannelURL(ChannelLatest) != LatestURL {
		t.Fatalf("latest URL = %q", ChannelURL(ChannelLatest))
	}
	if ChannelURL(ChannelStable) != StableURL {
		t.Fatalf("stable URL = %q", ChannelURL(ChannelStable))
	}
}

func TestChannelSwitchingAndNoDowngrade(t *testing.T) {
	mainArchive := pack(t, "cat-0.1.0-main.5.abc1234", map[string]string{"catd": "main catd"})
	stableArchive := pack(t, "cat-v0.2.0", map[string]string{"catd": "stable 0.2.0 catd"})
	stableVersion := "0.1.0"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/update.json":
			m := release("0.1.0-main.5.abc1234", mainArchive)(srv.URL)
			m.Packages[Catd][runtime.GOOS+"/"+runtime.GOARCH] = pluginhost.Artifact{
				URL:    srv.URL + "/main.zip",
				SHA256: m.Packages[Catd][runtime.GOOS+"/"+runtime.GOARCH].SHA256,
			}
			json.NewEncoder(w).Encode(m)
		case "/stable/update.json":
			m := release(stableVersion, stableArchive)(srv.URL)
			m.Packages[Catd][runtime.GOOS+"/"+runtime.GOARCH] = pluginhost.Artifact{
				URL:    srv.URL + "/stable.zip",
				SHA256: m.Packages[Catd][runtime.GOOS+"/"+runtime.GOARCH].SHA256,
			}
			json.NewEncoder(w).Encode(m)
		case "/main.zip":
			w.Write(mainArchive)
		case "/stable.zip":
			w.Write(stableArchive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "catd"), []byte("old catd"), 0o755); err != nil {
		t.Fatal(err)
	}

	u := New("", "0.1.0", Catd, t.TempDir())
	u.Exe, u.root, u.rel = filepath.Join(root, "catd"), root, "catd"
	u.ChannelURLs = map[string]string{
		ChannelLatest: srv.URL + "/latest/update.json",
		ChannelStable: srv.URL + "/stable/update.json",
	}
	if s := u.Status(); s.Channel != ChannelLatest || s.ChannelLocked {
		t.Fatalf("initial status: %+v", s)
	}
	if s := u.Check(context.Background()); s.State != Ready || s.Latest != "0.1.0-main.5.abc1234" || s.Channel != ChannelLatest {
		t.Fatalf("latest check: %+v", s)
	}

	if err := u.SetChannel(ChannelStable); err != nil {
		t.Fatal(err)
	}
	if s := u.Status(); s.Channel != ChannelStable || s.State != Current || s.Latest != "" {
		t.Fatalf("after switching to stable: %+v", s)
	}
	if s := u.Check(context.Background()); s.State != Current || s.Channel != ChannelStable {
		t.Fatalf("stable check at 0.1.0: %+v", s)
	}

	uMain := New("", "0.1.0-main.5.abc1234", Catd, t.TempDir())
	uMain.Exe, uMain.root, uMain.rel = filepath.Join(root, "catd"), root, "catd"
	uMain.ChannelURLs = u.ChannelURLs
	if err := uMain.SetChannel(ChannelStable); err != nil {
		t.Fatal(err)
	}
	if s := uMain.Check(context.Background()); s.State != Current || s.Latest != "" {
		t.Fatalf("main build on stable 0.1.0 should not downgrade: %+v", s)
	}

	stableVersion = "0.2.0"
	if s := uMain.Check(context.Background()); s.State != Ready || s.Latest != "0.2.0" || s.Channel != ChannelStable {
		t.Fatalf("main build on stable 0.2.0 should upgrade: %+v", s)
	}

	if err := uMain.ConfigureChannel(ChannelStable, true); err != nil {
		t.Fatal(err)
	}
	if err := uMain.SetChannel(ChannelLatest); err == nil {
		t.Fatal("locked updater allowed SetChannel")
	}
	uCustom := New(srv.URL+"/stable/update.json", "0.1.0", Catd, t.TempDir())
	if !uCustom.Status().ChannelLocked {
		t.Fatalf("custom URL should lock channel: %+v", uCustom.Status())
	}
	if err := uCustom.SetChannel(ChannelLatest); err == nil {
		t.Fatal("custom URL updater allowed SetChannel")
	}
}

func TestChannelABASwitchDoesNotReportCanceledAsFailed(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "catd"), []byte("old catd"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := New("", "0.1.0", Catd, t.TempDir())
	u.Exe, u.root, u.rel = filepath.Join(root, "catd"), root, "catd"
	u.ChannelURLs = map[string]string{
		ChannelLatest: srv.URL + "/latest",
		ChannelStable: srv.URL + "/stable",
	}

	done := make(chan Status, 1)
	go func() { done <- u.Check(context.Background()) }()
	<-started

	if err := u.SetChannel(ChannelStable); err != nil {
		t.Fatal(err)
	}
	if err := u.SetChannel(ChannelLatest); err != nil {
		t.Fatal(err)
	}
	if s := <-done; s.State == Failed {
		t.Fatalf("cancelled check after ABA switch polluted state: %+v", s)
	}
	if s := u.Status(); s.State != Current || s.Channel != ChannelLatest || s.Checking {
		t.Fatalf("final status after ABA switch: %+v", s)
	}
}

func TestCheckSetsCheckingAndDeduplicatesConcurrentCalls(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			close(started)
		}
		<-release
		_ = json.NewEncoder(w).Encode(Manifest{Version: "0.2.0"})
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "catd"), []byte("cur"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := New(srv.URL+"/update.json", "0.2.0", Catd, t.TempDir())
	u.Exe, u.root, u.rel = filepath.Join(root, "catd"), root, "catd"

	type res struct {
		status    Status
		completed bool
	}
	r1 := make(chan res, 1)
	r2 := make(chan res, 1)
	go func() {
		s, ok := u.CheckCompleted(context.Background())
		r1 <- res{s, ok}
	}()
	<-started

	if !u.Status().Checking {
		t.Fatalf("expected Checking=true during in-flight check")
	}

	go func() {
		s, ok := u.CheckCompleted(context.Background())
		r2 <- res{s, ok}
	}()
	time.Sleep(25 * time.Millisecond)
	close(release)

	got1 := <-r1
	got2 := <-r2
	if hits.Load() != 1 {
		t.Fatalf("manifest fetches = %d, want 1", hits.Load())
	}
	if !got1.completed || !got2.completed {
		t.Fatalf("expected both callers to complete: %+v %+v", got1, got2)
	}
	if got1.status.State != Current || got2.status.State != Current || got1.status.Checking || got2.status.Checking {
		t.Fatalf("unexpected statuses: %+v %+v", got1.status, got2.status)
	}
	if got1.status.CheckedAt == "" || got2.status.CheckedAt == "" {
		t.Fatalf("expected checked_at to be populated: %+v %+v", got1.status, got2.status)
	}
	if u.Status().Checking {
		t.Fatalf("Checking stayed true after completion")
	}
}

func TestAutoCheckSwitchControlsBackgroundChecks(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(Manifest{Version: "0.2.0"})
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "catd"), []byte("cur"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := New(srv.URL+"/update.json", "0.2.0", Catd, t.TempDir())
	u.Exe, u.root, u.rel = filepath.Join(root, "catd"), root, "catd"
	u.InitialCheckDelay = 15 * time.Millisecond
	u.CheckInterval = 30 * time.Millisecond
	u.ConfigureAuto(false, false)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	time.Sleep(80 * time.Millisecond)
	if got := hits.Load(); got != 0 {
		t.Fatalf("autoCheck=false triggered %d background checks, want 0", got)
	}

	if s := u.SetAutoCheck(true); !s.AutoCheck {
		t.Fatalf("SetAutoCheck(true) = %+v", s)
	}
	deadline := time.Now().Add(time.Second)
	for hits.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hits.Load() == 0 {
		t.Fatalf("enabling autoCheck did not trigger background check")
	}

	if s := u.SetAutoCheck(false); s.AutoCheck {
		t.Fatalf("SetAutoCheck(false) = %+v", s)
	}
	time.Sleep(25 * time.Millisecond)
	afterDisable := hits.Load()
	time.Sleep(80 * time.Millisecond)
	if got := hits.Load(); got != afterDisable {
		t.Fatalf("hits grew after disabling autoCheck: %d -> %d", afterDisable, got)
	}

	if s := u.Check(context.Background()); s.State != Current || s.AutoCheck {
		t.Fatalf("manual check while autoCheck=false: %+v", s)
	}
	if hits.Load() != afterDisable+1 {
		t.Fatalf("manual check did not fetch manifest: hits=%d, want %d", hits.Load(), afterDisable+1)
	}
}

func TestAutoRestartWaitsForIdleThenApplies(t *testing.T) {
	archive := pack(t, "cat-v0.2.0", map[string]string{
		"catd": "new catd",
	})
	u, root := installed(t, map[string]string{
		"catd": "old catd",
	}, release("0.2.0", archive), archive)
	u.InitialCheckDelay = 10 * time.Millisecond
	u.CheckInterval = time.Hour
	u.AutoRestartPoll = 15 * time.Millisecond
	u.ConfigureAuto(true, true)

	var idle atomic.Bool
	u.CanAutoRestart = func() bool { return idle.Load() }

	restarted := make(chan struct{})
	u.Restart = func() { close(restarted) }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	deadline := time.Now().Add(2 * time.Second)
	for u.Status().State != Ready && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if s := u.Status(); s.State != Ready || !s.AutoCheck || !s.AutoRestart {
		t.Fatalf("expected Ready with auto flags preserved, got %+v", s)
	}

	time.Sleep(60 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("auto-restarted while busy")
	default:
	}
	if got := read(t, filepath.Join(root, "catd")); got != "old catd" {
		t.Fatalf("binary modified while busy: %q", got)
	}

	idle.Store(true)
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for auto-restart, status=%+v", u.Status())
	}
	if got := read(t, filepath.Join(root, "catd")); got != "new catd" {
		t.Fatalf("after auto-restart binary = %q, want %q", got, "new catd")
	}
	if s := u.Status(); s.State != Restarting {
		t.Fatalf("state after auto-restart = %q, want %q", s.State, Restarting)
	}
}

func TestAutoRestartOffStaysReadyUntilEnabled(t *testing.T) {
	archive := pack(t, "cat-v0.2.0", map[string]string{
		"catd": "new catd",
	})
	u, root := installed(t, map[string]string{
		"catd": "old catd",
	}, release("0.2.0", archive), archive)
	u.ConfigureAuto(false, false)

	restarted := make(chan struct{})
	u.Restart = func() { close(restarted) }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	if s := u.Check(context.Background()); s.State != Ready || s.AutoCheck || s.AutoRestart {
		t.Fatalf("manual check status = %+v", s)
	}

	time.Sleep(60 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("restarted while autoRestart=false")
	default:
	}

	u.SetAutoRestart(true)
	select {
	case <-restarted:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for restart after SetAutoRestart(true), status=%+v", u.Status())
	}
	if got := read(t, filepath.Join(root, "catd")); got != "new catd" {
		t.Fatalf("after enabling autoRestart binary = %q, want %q", got, "new catd")
	}
}
