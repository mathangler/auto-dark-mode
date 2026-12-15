package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// The updater compares the running build against the newest release that the
// CI published on GitHub (a release only exists after a tag push built and
// uploaded the assets, so "there is a release" is the same as "there is a
// build"). It can then download the NSIS installer with live progress and run
// it silently, relaunching the app afterwards.
//
// Trust model (v2.0.6):
//   - Release metadata and asset bytes only come from GitHub over HTTPS. The
//     release API host, the browser download URL and every redirect target are
//     checked against trustedUpdateHosts (autodark_dev builds may relax this to
//     talk to a local test server, see update_dev.go).
//   - Only the exact installer asset for the running architecture is accepted:
//     autodark-<GOARCH>-installer.exe. There is no "pick any .exe" fallback.
//   - The release API's per-asset sha256 digest and size are the pinned
//     expectations. Both are verified while streaming the download and again
//     right before the installer is spawned. A release without a digest is
//     refused (fail closed) rather than installed unverified.
//   - Downloads land in a fresh %TEMP%\AutoDarkModeUpdate-<random> directory
//     under a fixed ASCII name; the helper .cmd contains no absolute paths so
//     non-ASCII user names / TEMP paths are expanded by cmd itself.

const (
	updateReleaseAPI  = "https://api.github.com/repos/mathangler/auto-dark-mode/releases/latest"
	updateReleasePage = "https://github.com/mathangler/auto-dark-mode/releases/latest"
	updateEventName   = "update:changed"
	updateCheckEvery  = 6 * time.Hour

	updateCheckTimeout    = 15 * time.Second
	updateDownloadTimeout = 10 * time.Minute // overall budget for one DownloadUpdate call
	updateAttemptTimeout  = 4 * time.Minute  // per HTTP attempt (a stalled connection is abandoned after this)
	updateAttemptsPerURL  = 2
	updateRetryDelay      = 800 * time.Millisecond
	updateMaxRedirects    = 5

	updateTempDirPrefix    = "AutoDarkModeUpdate-"
	updateHelperName       = "autodark-update.cmd"
	updateHelperLogName    = "autodark-update.log"
	updateHelperResultName = "autodark-update.result"
)

// trustedUpdateHosts is the allowlist for release builds: the API host, the
// browser download host and the GitHub asset CDNs that the download redirects
// to. Keep this list in sync with GitHub's redirect targets; an unknown host
// makes the update fail with a clear error instead of fetching from it.
var trustedUpdateHosts = map[string]struct{}{
	"github.com":                           {},
	"api.github.com":                       {},
	"objects.githubusercontent.com":        {},
	"release-assets.githubusercontent.com": {},
}

// UpdateInfo is both the state payload and what the UI renders.
type UpdateInfo struct {
	State      string `json:"state"` // idle|checking|uptodate|available|downloading|ready|installing|error
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	Notes      string `json:"notes"`
	ReleaseURL string `json:"releaseUrl"`
	AssetName  string `json:"assetName"`
	AssetURL   string `json:"assetUrl"`
	AssetID    int64  `json:"-"`
	Size       int64  `json:"size"`
	Progress   int    `json:"progress"`
	Error      string `json:"error"`
	Published  string `json:"published"`

	// AssetDigest is the lowercase hex sha256 from the release API's
	// assets[].digest ("sha256:<hex>"). It is not sent to the UI; it is the
	// value the downloaded file is verified against before installation.
	AssetDigest string `json:"-"`

	filePath string
}

type ghAsset struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
	UpdatedAt          string `json:"updated_at"`
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt string    `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

// updateState is guarded by updateMu; downloads and checks never run twice.
var (
	updateMu      sync.Mutex
	updateCurrent UpdateInfo
	updateBusy    bool
)

// Seams for tests (same-package); production code always uses the real ones.
var (
	fetchLatestReleaseFn = fetchLatestRelease
	downloadAssetFn      = downloadAsset
)

// updateURLPolicy is the trust policy for every URL the updater opens or
// follows. The zero value is the release policy: HTTPS only, trusted GitHub
// hosts only, default port. autodark_dev builds may relax it explicitly for a
// local test server (see update_dev.go).
type updateURLPolicy struct {
	allowInsecure bool // allow http:// (dev test servers only)
	allowAnyHost  bool // allow hosts outside trustedUpdateHosts (dev only)
}

// currentUpdateURLPolicy is the release policy unless a dev build opted into
// a local test endpoint.
func currentUpdateURLPolicy() updateURLPolicy {
	return devUpdateURLPolicy()
}

func isAllowedUpdateURL(policy updateURLPolicy, u *url.URL) bool {
	if u == nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if policy.allowInsecure {
		if scheme != "https" && scheme != "http" {
			return false
		}
	} else if scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	if policy.allowAnyHost {
		return u.Hostname() != ""
	}
	if _, ok := trustedUpdateHosts[strings.ToLower(u.Hostname())]; !ok {
		return false
	}
	if p := u.Port(); p != "" && p != "443" {
		return false
	}
	return true
}

// redactURLString keeps error/log messages useful without echoing query
// strings or userinfo that a URL might carry.
func redactURLString(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid url>"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// newUpdateHTTPClient builds a client that re-validates every redirect hop
// against the same URL policy as the initial request. Client.Timeout bounds
// the whole exchange (0 means the caller's context does).
func newUpdateHTTPClient(timeout time.Duration, policy updateURLPolicy) *http.Client {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = base.Clone()
		transport.ResponseHeaderTimeout = 30 * time.Second
		transport.IdleConnTimeout = 30 * time.Second
	} else {
		transport = &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= updateMaxRedirects {
				return fmt.Errorf("更新请求重定向次数过多")
			}
			if !isAllowedUpdateURL(policy, req.URL) {
				return fmt.Errorf("拒绝重定向到不受信任的地址：%s", redactURLString(req.URL.String()))
			}
			return nil
		},
	}
}

func (a *App) emitUpdate() {
	updateMu.Lock()
	info := updateCurrent
	updateMu.Unlock()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, updateEventName, info)
	}
}

// GetUpdateInfo returns the last known update state (used by GetState).
func (a *App) GetUpdateInfo() UpdateInfo {
	updateMu.Lock()
	defer updateMu.Unlock()
	return updateCurrent
}

// CheckForUpdate asks GitHub for the latest published release and compares its
// version with this build.
func (a *App) CheckForUpdate() (UpdateInfo, error) {
	updateMu.Lock()
	if updateBusy {
		info := updateCurrent
		updateMu.Unlock()
		return info, nil
	}
	prev := updateCurrent
	updateBusy = true
	updateCurrent = UpdateInfo{State: "checking", Current: Version, Progress: 0}
	updateMu.Unlock()
	a.emitUpdate()

	info, err := fetchLatestReleaseFn(Version)

	updateMu.Lock()
	updateBusy = false
	preservedReady := false
	switch {
	case err != nil:
		// A failed background check must not throw away an installer that was
		// already downloaded and verified: keep showing it as ready.
		if prev.State == "ready" && prev.filePath != "" {
			updateCurrent = prev
			preservedReady = true
		} else {
			updateCurrent = UpdateInfo{State: "error", Current: Version, Error: err.Error(), ReleaseURL: updateReleasePage}
		}
	default:
		// Same release and same asset bytes as the downloaded package: keep
		// the ready state (and filePath) instead of asking for a re-download.
		if prev.State == "ready" && prev.filePath != "" && info.State == "available" &&
			prev.Latest == info.Latest && prev.AssetName == info.AssetName &&
			prev.AssetDigest == info.AssetDigest && prev.AssetDigest != "" &&
			prev.Size == info.Size && prev.AssetURL == info.AssetURL {
			info.State = "ready"
			info.Progress = 100
			info.filePath = prev.filePath
			preservedReady = true
		}
		updateCurrent = info
	}
	out := updateCurrent
	updateMu.Unlock()

	if err != nil {
		diagLog("update: check failed: %v", err)
	} else {
		diagLog("update: check current=%s latest=%s state=%s", out.Current, out.Latest, out.State)
	}
	if preservedReady {
		diagLog("update: kept downloaded installer ready (state=%s)", out.State)
	}
	a.emitUpdate()
	return out, err
}

func fetchLatestRelease(current string) (UpdateInfo, error) {
	policy := currentUpdateURLPolicy()
	client := newUpdateHTTPClient(updateCheckTimeout, policy)
	return fetchLatestReleaseFrom(updateAPIURL(), current, client, policy)
}

// fetchLatestReleaseFrom is the testable HTTP half; apiURL may point at an
// httptest server when combined with a permissive policy.
func fetchLatestReleaseFrom(apiURL, current string, client *http.Client, policy updateURLPolicy) (UpdateInfo, error) {
	u, err := url.Parse(apiURL)
	if err != nil || !isAllowedUpdateURL(policy, u) {
		return UpdateInfo{}, fmt.Errorf("更新 API 地址不受信任：%s", redactURLString(apiURL))
	}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	req.Header.Set("User-Agent", "AutoDarkMode/"+current)
	req.Header.Set("Accept", "application/vnd.github+json")
	// Deliberately no X-GitHub-Api-Version override: the default response is
	// what was verified to include assets[].digest ("sha256:...").

	resp, err := client.Do(req)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("无法连接 GitHub：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return UpdateInfo{}, fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
	}

	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return UpdateInfo{}, fmt.Errorf("无法解析发布信息：%v", err)
	}
	return releaseInfoFrom(rel, current, goruntime.GOARCH, policy), nil
}

// expectedInstallerAssetName is the only asset the updater will ever run. CI
// builds it with `wails build -nsis` (build/windows/installer/project.nsi uses
// ${INFO_PROJECTNAME}-${ARCH}-installer.exe).
func expectedInstallerAssetName(goarch string) string {
	return "autodark-" + goarch + "-installer.exe"
}

// localInstallerName is the fixed ASCII filename used inside the per-update
// temporary directory. It never comes from the remote asset name.
func localInstallerName() string {
	return expectedInstallerAssetName(goruntime.GOARCH)
}

func selectInstallerAsset(assets []ghAsset, goarch string) (ghAsset, bool) {
	want := expectedInstallerAssetName(goarch)
	for _, a := range assets {
		if a.Name == want {
			return a, true
		}
	}
	return ghAsset{}, false
}

// parseSHA256Digest accepts the GitHub form "sha256:<64 hex>" (case
// insensitive) and, defensively, a bare 64-char hex string. A missing digest
// is an error: callers must fail closed instead of installing unverified
// bytes. This is why a release whose asset has no digest is reported as an
// error, not offered for download.
func parseSHA256Digest(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("缺少 sha256 摘要")
	}
	if i := strings.IndexByte(s, ':'); i >= 0 {
		alg := strings.ToLower(strings.TrimSpace(s[:i]))
		if alg != "sha256" {
			return "", fmt.Errorf("不支持的摘要算法 %q", alg)
		}
		s = strings.TrimSpace(s[i+1:])
	}
	if len(s) != 64 {
		return "", fmt.Errorf("sha256 应为 64 位十六进制，实际 %d 位", len(s))
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return "", fmt.Errorf("sha256 含非十六进制字符")
		}
	}
	return strings.ToLower(s), nil
}

// releaseInfoFrom turns a GitHub release payload into the UI state. It is a
// pure function so version/asset/digest decisions are easy to unit test.
func releaseInfoFrom(rel ghRelease, current, goarch string, policy updateURLPolicy) UpdateInfo {
	latest := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	info := UpdateInfo{
		Current:    current,
		Latest:     latest,
		Notes:      truncate(rel.Body, 600),
		ReleaseURL: rel.HTMLURL,
		Published:  rel.PublishedAt,
	}
	if ru, err := url.Parse(info.ReleaseURL); err != nil || ru.Scheme != "https" || !strings.EqualFold(ru.Hostname(), "github.com") {
		info.ReleaseURL = updateReleasePage
	}

	if latest == "" {
		info.State = "error"
		info.Error = "发布信息缺少版本号"
		return info
	}
	if compareVersions(latest, current) <= 0 {
		info.State = "uptodate"
		return info
	}

	// A newer release exists. From here on any missing/invalid piece of the
	// install package is an explicit error, never a silent "up to date" and
	// never a fallback to some other .exe asset.
	asset, ok := selectInstallerAsset(rel.Assets, goarch)
	if !ok {
		info.State = "error"
		info.Error = fmt.Sprintf("发布 v%s 缺少适用于当前架构（%s）的安装包 %s", latest, goarch, expectedInstallerAssetName(goarch))
		return info
	}
	digest, err := parseSHA256Digest(asset.Digest)
	if err != nil {
		info.State = "error"
		info.Error = fmt.Sprintf("发布资产 %s 缺少可用的 sha256 摘要（%v）；出于安全考虑不提供自动更新", asset.Name, err)
		diagLog("update: refusing release %s: asset %s digest invalid: %v", latest, asset.Name, err)
		return info
	}
	if asset.Size <= 0 {
		info.State = "error"
		info.Error = fmt.Sprintf("发布资产 %s 的大小无效（%d）", asset.Name, asset.Size)
		return info
	}
	au, err := url.Parse(asset.BrowserDownloadURL)
	if err != nil || !isAllowedUpdateURL(policy, au) {
		info.State = "error"
		info.Error = fmt.Sprintf("发布资产 %s 的下载地址不受信任：%s", asset.Name, redactURLString(asset.BrowserDownloadURL))
		return info
	}

	info.AssetName = asset.Name
	info.AssetURL = asset.BrowserDownloadURL
	info.AssetID = asset.ID
	info.Size = asset.Size
	info.AssetDigest = digest
	info.State = "available"
	return info
}

// downloadConfig bundles the timeouts/limits/trust policy and HTTP client used
// by downloadAsset. defaultDownloadConfig holds the production values; tests
// build a config with short timeouts and a permissive policy.
type downloadConfig struct {
	client             *http.Client
	policy             updateURLPolicy
	attemptTimeout     time.Duration
	attemptsPerURL     int
	retryDelay         time.Duration
	includeAPIFallback bool
}

func defaultDownloadConfig() downloadConfig {
	policy := currentUpdateURLPolicy()
	return downloadConfig{
		client:         newUpdateHTTPClient(0, policy),
		policy:         policy,
		attemptTimeout: updateAttemptTimeout,
		attemptsPerURL: updateAttemptsPerURL,
		retryDelay:     updateRetryDelay,
		// The api.github.com asset endpoint is a fallback for the real
		// GitHub API only; a dev build pointed at a local fake API must not
		// fall back to the real repository's asset IDs.
		includeAPIFallback: updateAPIURL() == updateReleaseAPI,
	}
}

// DownloadUpdate downloads the installer asset, emitting progress events.
func (a *App) DownloadUpdate() error {
	updateMu.Lock()
	info := updateCurrent
	if updateBusy || info.State != "available" || info.AssetURL == "" {
		updateMu.Unlock()
		return nil
	}
	if _, err := parseSHA256Digest(info.AssetDigest); err != nil {
		updateCurrent.State = "error"
		updateCurrent.Error = "更新包缺少可校验的 sha256 摘要，已拒绝下载"
		updateMu.Unlock()
		a.emitUpdate()
		return fmt.Errorf("更新包缺少可校验的 sha256 摘要")
	}
	if info.Size <= 0 {
		updateCurrent.State = "error"
		updateCurrent.Error = "更新包大小无效，已拒绝下载"
		updateMu.Unlock()
		a.emitUpdate()
		return fmt.Errorf("更新包大小无效")
	}
	updateBusy = true
	updateCurrent.State = "downloading"
	updateCurrent.Progress = 0
	updateCurrent.Error = ""
	updateCurrent.filePath = ""
	updateMu.Unlock()
	a.emitUpdate()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateDownloadTimeout)
		defer cancel()

		path, err := downloadAssetFn(ctx, defaultDownloadConfig(), info, func(pct int) {
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			updateMu.Lock()
			if updateCurrent.State == "downloading" {
				updateCurrent.Progress = pct
			}
			updateMu.Unlock()
			a.emitUpdate()
		})

		updateMu.Lock()
		updateBusy = false
		if err != nil {
			updateCurrent.State = "error"
			updateCurrent.Error = err.Error()
			updateCurrent.Progress = 0
			updateCurrent.filePath = ""
		} else {
			updateCurrent.State = "ready"
			updateCurrent.Error = ""
			updateCurrent.Progress = 100
			updateCurrent.filePath = path
		}
		out := updateCurrent
		updateMu.Unlock()

		if err != nil {
			diagLog("update: download failed: %v", err)
		} else {
			diagLog("update: downloaded %s -> %s (sha256 %s, %d bytes)", out.AssetName, out.filePath, out.AssetDigest, out.Size)
		}
		a.emitUpdate()
	}()
	return nil
}

// downloadAsset downloads info.AssetURL (and the API asset endpoint fallback)
// into a fresh temp directory and verifies exact size + sha256 before
// returning the path. Every URL and redirect is checked against cfg.policy.
func downloadAsset(ctx context.Context, cfg downloadConfig, info UpdateInfo, onProgress func(int)) (string, error) {
	wantDigest, err := parseSHA256Digest(info.AssetDigest)
	if err != nil {
		return "", fmt.Errorf("更新包缺少有效的 sha256 摘要：%v", err)
	}
	if info.Size <= 0 {
		return "", fmt.Errorf("更新包大小无效（%d）", info.Size)
	}

	urls := make([]string, 0, 2)
	if info.AssetURL != "" {
		urls = append(urls, info.AssetURL)
	}
	if cfg.includeAPIFallback && info.AssetID > 0 {
		urls = append(urls, fmt.Sprintf("https://api.github.com/repos/mathangler/auto-dark-mode/releases/assets/%d", info.AssetID))
	}
	if len(urls) == 0 {
		return "", fmt.Errorf("没有可用的下载地址")
	}

	attempts := cfg.attemptsPerURL
	if attempts < 1 {
		attempts = 1
	}
	if onProgress == nil {
		onProgress = func(int) {}
	}

	var lastErr error
	for ui, rawURL := range urls {
		for attempt := 1; attempt <= attempts; attempt++ {
			if cerr := ctx.Err(); cerr != nil {
				if lastErr != nil {
					return "", fmt.Errorf("%v（%v）", lastErr, cerr)
				}
				return "", fmt.Errorf("更新下载已超时或被取消：%v", cerr)
			}
			path, derr := downloadAttempt(ctx, cfg, rawURL, info, wantDigest, onProgress)
			if derr == nil {
				onProgress(100)
				return path, nil
			}
			lastErr = fmt.Errorf("%s：%v", redactURLString(rawURL), derr)
			diagLog("update: download attempt %d/%d failed via %s: %v", attempt, attempts, redactURLString(rawURL), derr)
			onProgress(0)
			if attempt < attempts || ui < len(urls)-1 {
				if !sleepCtx(ctx, cfg.retryDelay) {
					return "", fmt.Errorf("%v（%v）", lastErr, ctx.Err())
				}
			}
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("没有可用的下载地址")
	}
	return "", lastErr
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// downloadAttempt performs one HTTP GET. On success it returns the path of the
// verified installer inside a new unique temp directory; on any failure it
// removes that directory again.
func downloadAttempt(ctx context.Context, cfg downloadConfig, rawURL string, info UpdateInfo, wantDigest string, onProgress func(int)) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("下载地址无效")
	}
	if !isAllowedUpdateURL(cfg.policy, u) {
		return "", fmt.Errorf("拒绝从不信任的地址下载更新：%s", redactURLString(rawURL))
	}

	attemptCtx := ctx
	if cfg.attemptTimeout > 0 {
		var cancel context.CancelFunc
		attemptCtx, cancel = context.WithTimeout(ctx, cfg.attemptTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "AutoDarkMode/"+Version)
	// Ask the API endpoint for the raw bytes (ignored by the CDN URL).
	req.Header.Set("Accept", "application/octet-stream")

	resp, err := cfg.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}

	dir, err := os.MkdirTemp("", updateTempDirPrefix)
	if err != nil {
		return "", fmt.Errorf("创建更新临时目录失败：%v", err)
	}
	// From here on any error must remove this freshly created directory.
	cleanup := func() { _ = os.RemoveAll(dir) }
	dest := filepath.Join(dir, localInstallerName())
	part := dest + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		cleanup()
		return "", fmt.Errorf("创建更新包文件失败：%v", err)
	}

	total := info.Size
	h := sha256.New()
	buf := make([]byte, 64*1024)
	var done int64
	last := time.Now()
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if done+int64(n) > total {
				_ = f.Close()
				cleanup()
				return "", fmt.Errorf("下载内容超过发布信息声明的大小（期望 %d 字节）", total)
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				cleanup()
				return "", fmt.Errorf("写入更新包失败：%v", werr)
			}
			_, _ = h.Write(buf[:n])
			done += int64(n)
			if time.Since(last) > 120*time.Millisecond {
				last = time.Now()
				onProgress(int(done * 100 / total))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			cleanup()
			return "", fmt.Errorf("下载中断：%v", rerr)
		}
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", fmt.Errorf("保存更新包失败：%v", err)
	}
	if done != total {
		cleanup()
		return "", fmt.Errorf("下载大小不符：得到 %d 字节，期望 %d 字节", done, total)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != wantDigest {
		cleanup()
		return "", fmt.Errorf("sha256 校验失败：得到 %s，期望 %s", got, wantDigest)
	}
	if err := os.Rename(part, dest); err != nil {
		cleanup()
		return "", fmt.Errorf("保存更新包失败：%v", err)
	}
	return dest, nil
}

// verifyUpdateFile re-checks a downloaded installer against the pinned size
// and sha256. It is called by InstallUpdate immediately before the helper is
// launched, so a file swapped after the download is rejected.
func verifyUpdateFile(path, wantDigest string, wantSize int64) error {
	if wantSize <= 0 {
		return fmt.Errorf("缺少有效的期望大小")
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("更新包不存在：%v", err)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("更新包不是普通文件")
	}
	if fi.Size() != wantSize {
		return fmt.Errorf("更新包大小不符：%d != %d", fi.Size(), wantSize)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法读取更新包：%v", err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return fmt.Errorf("读取更新包失败：%v", err)
	}
	if n != wantSize {
		return fmt.Errorf("更新包大小不符：%d != %d", n, wantSize)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if got != wantDigest {
		return fmt.Errorf("sha256 不一致：得到 %s，期望 %s", got, wantDigest)
	}
	return nil
}

// removeDownloadedUpdate deletes the installer (and, when it is one of our
// unique temp directories, that directory). Anything outside the
// AutoDarkModeUpdate-* directories is only removed file-by-file.
func removeDownloadedUpdate(filePath string) {
	if filePath == "" {
		return
	}
	dir := filepath.Dir(filePath)
	if strings.HasPrefix(filepath.Base(dir), updateTempDirPrefix) &&
		strings.EqualFold(filepath.Clean(filepath.Dir(dir)), filepath.Clean(os.TempDir())) {
		_ = os.RemoveAll(dir)
		return
	}
	_ = os.Remove(filePath)
}

// buildHelperScript returns the .cmd that runs the installer silently after
// this process has exited, logs the installer exit code, records it for the
// relaunched app and then starts the installed app.
//
// The script must stay pure ASCII: cmd.exe reads .cmd files in the OEM code
// page, so any literal non-ASCII path (e.g. a Chinese user name in %TEMP%)
// would be mojibake. All paths are therefore %~dp0 (the helper's own unique
// temp directory) or environment-variable based (%TEMP%, %APPDATA%,
// %LOCALAPPDATA%), which cmd expands from the Unicode environment block.
func buildHelperScript(installerName string) string {
	lines := []string{
		"@echo off",
		"setlocal",
		`set "LOG=%TEMP%\` + updateHelperLogName + `"`,
		`set "RESULT=%TEMP%\` + updateHelperResultName + `"`,
		`echo [%date% %time%] helper start >> "%LOG%"`,
		// Clear any stale failure marker before starting; the real exit code
		// is written once the installer returns.
		`>"%RESULT%" echo 0`,
		`"%SystemRoot%\System32\ping.exe" -n 3 127.0.0.1 >nul`,
		`"%~dp0` + installerName + `" /S`,
		`set "RC=%ERRORLEVEL%"`,
		`echo [%date% %time%] installer exit %RC% >> "%LOG%"`,
		`>"%RESULT%" echo %RC%`,
		`if not "%RC%"=="0" echo [%date% %time%] installer failed rc=%RC% >> "%LOG%"`,
		`if exist "%APPDATA%\Microsoft\Windows\Start Menu\Programs\Auto Dark Mode.lnk" (`,
		`  start "" "%APPDATA%\Microsoft\Windows\Start Menu\Programs\Auto Dark Mode.lnk"`,
		`) else (`,
		`  if exist "%LOCALAPPDATA%\Programs\Auto Dark Mode\autodark.exe" start "" "%LOCALAPPDATA%\Programs\Auto Dark Mode\autodark.exe"`,
		`)`,
		`if "%RC%"=="0" del "%~dp0` + installerName + `" >nul 2>&1`,
		// Self-delete after exiting batch processing. A plain trailing
		// `del "%~f0"` makes cmd try to read the already-deleted file and
		// print "The batch file cannot be found."; the (goto) idiom ends
		// processing first, then deletes.
		`(goto) 2>nul & del "%~f0"`,
		"",
	}
	return strings.Join(lines, "\r\n")
}

// updateHelperResultPath / updateHelperLogPath are written by the helper in
// %TEMP% under fixed ASCII names (the helper itself never embeds this path).
// They deliberately use the TEMP environment variable (falling back to
// os.TempDir) because the helper script refers to %TEMP%; Go's os.TempDir()
// prefers TMP on Windows, and the two can differ in custom setups.
func updateHelperBaseDir() string {
	if v := strings.TrimSpace(os.Getenv("TEMP")); v != "" {
		return v
	}
	return os.TempDir()
}

func updateHelperResultPath() string {
	return filepath.Join(updateHelperBaseDir(), updateHelperResultName)
}

func updateHelperLogPath() string {
	return filepath.Join(updateHelperBaseDir(), updateHelperLogName)
}

// consumeUpdateHelperResult reads and removes the result marker written by the
// previous update helper. ok is false when no parsable marker exists.
func consumeUpdateHelperResult() (rc int, ok bool) {
	b, err := os.ReadFile(updateHelperResultPath())
	if err != nil {
		return 0, false
	}
	_ = os.Remove(updateHelperResultPath())
	s := strings.TrimSpace(string(b))
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return v, true
}

// surfaceUpdateHelperFailure consumes the previous helper's result marker and,
// when it reports a non-zero installer exit code, publishes a user-visible
// error instead of silently pretending the update succeeded. It returns true
// when such a failure was surfaced (the caller skips the immediate re-check so
// the error stays visible until the user retries).
func (a *App) surfaceUpdateHelperFailure() bool {
	rc, ok := consumeUpdateHelperResult()
	if !ok || rc == 0 {
		return false
	}
	msg := fmt.Sprintf("上次更新安装未成功（安装器退出码 %d）。可查看 %s 后重试。", rc, updateHelperLogPath())
	updateMu.Lock()
	updateCurrent = UpdateInfo{State: "error", Current: Version, Error: msg, ReleaseURL: updateReleasePage}
	updateMu.Unlock()
	diagLog("update: previous installer failed with exit code %d", rc)
	a.emitUpdate()
	return true
}

// InstallUpdate verifies the downloaded installer once more and then runs it
// silently. The app quits first; a small ASCII helper script waits for the
// installer to finish, records its exit code and relaunches the installed
// application (the installer only auto-runs the app in interactive mode, not
// with /S).
func (a *App) InstallUpdate() error {
	updateMu.Lock()
	if updateBusy || updateCurrent.State != "ready" || updateCurrent.filePath == "" {
		updateMu.Unlock()
		return fmt.Errorf("没有可安装的更新包")
	}
	updateBusy = true
	updateCurrent.State = "installing"
	updateCurrent.Error = ""
	info := updateCurrent
	updateMu.Unlock()
	a.emitUpdate()

	fail := func(err error) error {
		updateMu.Lock()
		updateBusy = false
		updateCurrent.State = "error"
		updateCurrent.Error = err.Error()
		updateCurrent.Progress = 0
		updateCurrent.filePath = ""
		updateMu.Unlock()
		diagLog("update: install failed: %v", err)
		a.emitUpdate()
		return err
	}

	wantDigest, err := parseSHA256Digest(info.AssetDigest)
	if err != nil {
		removeDownloadedUpdate(info.filePath)
		return fail(fmt.Errorf("更新包缺少有效的 sha256 摘要，已删除：%v", err))
	}
	if filepath.Base(info.filePath) != localInstallerName() {
		removeDownloadedUpdate(info.filePath)
		return fail(fmt.Errorf("更新包文件名异常，已删除：%s", filepath.Base(info.filePath)))
	}
	// Re-hash immediately before executing: a file replaced after the download
	// must never reach the installer.
	if err := verifyUpdateFile(info.filePath, wantDigest, info.Size); err != nil {
		removeDownloadedUpdate(info.filePath)
		return fail(fmt.Errorf("更新包校验失败，已删除：%v", err))
	}

	helperPath := filepath.Join(filepath.Dir(info.filePath), updateHelperName)
	script := buildHelperScript(localInstallerName())
	if err := os.WriteFile(helperPath, []byte(script), 0o600); err != nil {
		removeDownloadedUpdate(info.filePath)
		return fail(fmt.Errorf("写入更新助手失败：%v", err))
	}

	// `start` detaches the helper from this process tree: spawning cmd directly
	// made the child die together with the app, so the installer never ran.
	cmd := exec.Command("cmd.exe", "/C", "start", "", "/MIN", helperPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008} // DETACHED_PROCESS
	if err := cmd.Start(); err != nil {
		removeDownloadedUpdate(info.filePath)
		return fail(fmt.Errorf("启动更新助手失败：%v", err))
	}

	diagLog("update: installing %s (sha256 %s, %d bytes)", info.filePath, wantDigest, info.Size)
	go func() {
		time.Sleep(500 * time.Millisecond)
		a.requestQuit()
	}()
	return nil
}

// autoCheckUpdates runs a quiet check shortly after startup and then every few
// hours. Failures stay silent: an offline machine must not nag the user.
func (a *App) autoCheckUpdates() {
	// The helper from the previous update attempt records the installer exit
	// code in %TEMP%. A non-zero code is surfaced as an error instead of being
	// silently swallowed by a fresh check. Consume the marker immediately at
	// startup, before the 10s delay: a user-initiated check/download can start
	// meanwhile, and the marker would otherwise overwrite a busy state (or be
	// overwritten by the in-flight operation) and the failure notice would be
	// lost for good.
	firstCheck := !a.surfaceUpdateHelperFailure()
	time.Sleep(10 * time.Second)

	if firstCheck && a.GetConfig().AutoUpdateCheck {
		if _, err := a.CheckForUpdate(); err == nil {
			updateMu.Lock()
			state := updateCurrent.State
			updateMu.Unlock()
			if state == "available" {
				diagLog("update: new version available, notifying UI")
				// Dev-only hooks (autodark_dev build tag): auto-download and
				// auto-install for end-to-end tests. No-ops in release builds.
				a.maybeAutoUpdate()
			}
		}
	}
	ticker := time.NewTicker(updateCheckEvery)
	defer ticker.Stop()
	for range ticker.C {
		if a.GetConfig().AutoUpdateCheck {
			a.CheckForUpdate()
		}
	}
}

// compareVersions compares dotted numeric versions ("2.0.0" vs "2.0.1").
// Pre-release/build metadata semantics are still the simple numeric compare
// from v2.0.0; releases are expected to use stable x.y.z tags.
func compareVersions(a, b string) int {
	pa := splitVersion(a)
	pb := splitVersion(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func splitVersion(v string) [3]int {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	for i, part := range strings.Split(v, ".") {
		if i >= 3 {
			break
		}
		n, _ := strconv.Atoi(strings.TrimSpace(part))
		out[i] = n
	}
	return out
}

func truncate(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "…"
}
