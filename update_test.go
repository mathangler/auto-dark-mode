package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func permissiveTestPolicy() updateURLPolicy {
	return updateURLPolicy{allowInsecure: true, allowAnyHost: true}
}

func installerAsset(name string, size int64, digest string, id int64) ghAsset {
	return ghAsset{
		ID:                 id,
		Name:               name,
		Size:               size,
		Digest:             digest,
		BrowserDownloadURL: "https://github.com/mathangler/auto-dark-mode/releases/download/v9.9.9/" + name,
	}
}

func testRelease(assets ...ghAsset) ghRelease {
	return ghRelease{
		TagName:     "v2.0.6",
		Body:        "release notes",
		HTMLURL:     "https://github.com/mathangler/auto-dark-mode/releases/tag/v2.0.6",
		PublishedAt: "2026-12-15T00:00:00Z",
		Assets:      assets,
	}
}

// isolateTemp points os.TempDir() at a per-test directory so updater temp
// directories/result markers never touch the real %TEMP%.
func isolateTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	return dir
}

// saveUpdateGlobals snapshots the package-level updater state + test seams and
// restores them when the test ends.
func saveUpdateGlobals(t *testing.T) {
	t.Helper()
	updateMu.Lock()
	oldCurrent, oldBusy := updateCurrent, updateBusy
	updateMu.Unlock()
	oldFetch, oldDownload := fetchLatestReleaseFn, downloadAssetFn
	t.Cleanup(func() {
		updateMu.Lock()
		updateCurrent, updateBusy = oldCurrent, oldBusy
		updateMu.Unlock()
		fetchLatestReleaseFn, downloadAssetFn = oldFetch, oldDownload
	})
}

func setUpdateCurrentForTest(info UpdateInfo) {
	updateMu.Lock()
	updateCurrent = info
	updateMu.Unlock()
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func updateSnapshot() (UpdateInfo, bool) {
	updateMu.Lock()
	defer updateMu.Unlock()
	return updateCurrent, updateBusy
}

func testDownloadCfg(policy updateURLPolicy, attempts int, attemptTimeout time.Duration) downloadConfig {
	return downloadConfig{
		client:             newUpdateHTTPClient(5*time.Second, policy),
		policy:             policy,
		attemptTimeout:     attemptTimeout,
		attemptsPerURL:     attempts,
		retryDelay:         2 * time.Millisecond,
		includeAPIFallback: false,
	}
}

// --- version / digest / asset-selection pure functions ----------------------

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0.5", "2.0.5", 0},
		{"2.0.6", "2.0.5", 1},
		{"2.0.4", "2.0.5", -1},
		{"v2.0.6", "2.0.5", 1},
		{"2.1.0", "2.0.9", 1},
		{"2.0.10", "2.0.9", 1},
		{"v2.0.5", "v2.0.5", 0},
		{"3.0.0", "2.99.99", 1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseSHA256Digest(t *testing.T) {
	upper := strings.ToUpper(testDigest)
	ok := []string{
		"sha256:" + testDigest,
		"sha256:" + upper,
		"SHA256:" + testDigest,
		" " + testDigest + " ",
		testDigest,
	}
	for _, in := range ok {
		got, err := parseSHA256Digest(in)
		if err != nil || got != testDigest {
			t.Errorf("parseSHA256Digest(%q) = %q, %v; want %q, nil", in, got, err, testDigest)
		}
	}
	bad := []string{
		"",
		"   ",
		"sha256:",
		"sha512:" + testDigest,
		"sha256:abc",
		"sha256:" + testDigest + "0",
		"sha256:" + strings.Repeat("z", 64),
		"md5:0123456789abcdef0123456789abcdef",
	}
	for _, in := range bad {
		if got, err := parseSHA256Digest(in); err == nil {
			t.Errorf("parseSHA256Digest(%q) = %q, nil; want error", in, got)
		}
	}
}

func TestExpectedInstallerAssetName(t *testing.T) {
	if got := expectedInstallerAssetName("amd64"); got != "autodark-amd64-installer.exe" {
		t.Errorf("amd64 name = %q", got)
	}
	if got := expectedInstallerAssetName("arm64"); got != "autodark-arm64-installer.exe" {
		t.Errorf("arm64 name = %q", got)
	}
}

func TestSelectInstallerAssetExactArchOnly(t *testing.T) {
	assets := []ghAsset{
		installerAsset("autodark.exe", 10, testDigest, 1),
		installerAsset("autodark-arm64-installer.exe", 11, testDigest, 2),
		installerAsset("autodark-amd64-installer.exe", 12, testDigest, 3),
	}
	got, ok := selectInstallerAsset(assets, "amd64")
	if !ok || got.Name != "autodark-amd64-installer.exe" || got.ID != 3 {
		t.Fatalf("amd64 selection = %+v, %v", got, ok)
	}
	got, ok = selectInstallerAsset(assets, "arm64")
	if !ok || got.Name != "autodark-arm64-installer.exe" || got.ID != 2 {
		t.Fatalf("arm64 selection = %+v, %v", got, ok)
	}
	if _, ok := selectInstallerAsset(assets, "386"); ok {
		t.Fatal("386 must not match any asset")
	}
	// No fallback to the portable exe or to a name that merely contains the
	// expected string.
	onlyPortable := []ghAsset{installerAsset("autodark.exe", 10, testDigest, 1)}
	if _, ok := selectInstallerAsset(onlyPortable, "amd64"); ok {
		t.Fatal("portable exe must never be selected as installer")
	}
	fuzzy := []ghAsset{installerAsset("prefix-autodark-amd64-installer.exe", 10, testDigest, 1)}
	if _, ok := selectInstallerAsset(fuzzy, "amd64"); ok {
		t.Fatal("asset selection must be an exact name match")
	}
	// Case matters: the CI-built name is lowercase.
	upper := []ghAsset{installerAsset("AutoDark-amd64-installer.exe", 10, testDigest, 1)}
	if _, ok := selectInstallerAsset(upper, "amd64"); ok {
		t.Fatal("asset selection must be exact (case sensitive)")
	}
}

// --- release metadata decisions --------------------------------------------

func TestReleaseInfoFromAvailable(t *testing.T) {
	asset := installerAsset("autodark-amd64-installer.exe", 1234, "sha256:"+strings.ToUpper(testDigest), 7)
	rel := testRelease(
		installerAsset("autodark.exe", 999, testDigest, 6),
		asset,
	)
	info := releaseInfoFrom(rel, "2.0.5", "amd64", updateURLPolicy{})
	if info.State != "available" {
		t.Fatalf("state = %q (%s), want available", info.State, info.Error)
	}
	if info.AssetName != "autodark-amd64-installer.exe" || info.AssetID != 7 || info.Size != 1234 {
		t.Fatalf("asset fields = %+v", info)
	}
	if info.AssetDigest != testDigest {
		t.Fatalf("digest = %q, want lowercase %q", info.AssetDigest, testDigest)
	}
	if info.Latest != "2.0.6" {
		t.Fatalf("latest = %q", info.Latest)
	}
	if info.AssetURL != asset.BrowserDownloadURL {
		t.Fatalf("asset url = %q", info.AssetURL)
	}
}

func TestReleaseInfoFromMissingOrWrongAssetIsError(t *testing.T) {
	cases := []struct {
		name   string
		assets []ghAsset
	}{
		{"only portable", []ghAsset{installerAsset("autodark.exe", 10, testDigest, 1)}},
		{"only arm64", []ghAsset{installerAsset("autodark-arm64-installer.exe", 10, testDigest, 1)}},
		{"no assets", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			info := releaseInfoFrom(testRelease(c.assets...), "2.0.5", "amd64", updateURLPolicy{})
			if info.State != "error" {
				t.Fatalf("state = %q, want error (must not silently be uptodate/available)", info.State)
			}
			if !strings.Contains(info.Error, "autodark-amd64-installer.exe") {
				t.Fatalf("error should name the expected asset, got %q", info.Error)
			}
			if info.AssetURL != "" || info.AssetName != "" {
				t.Fatalf("error state must not carry a download url: %+v", info)
			}
		})
	}
}

func TestReleaseInfoFromDigestPolicy(t *testing.T) {
	// Missing/unsupported digest fails closed: no download is offered.
	for _, digest := range []string{"", "sha512:" + testDigest, "sha256:abc"} {
		rel := testRelease(installerAsset("autodark-amd64-installer.exe", 10, digest, 1))
		info := releaseInfoFrom(rel, "2.0.5", "amd64", updateURLPolicy{})
		if info.State != "error" {
			t.Errorf("digest %q: state = %q, want error", digest, info.State)
		}
		if info.AssetURL != "" {
			t.Errorf("digest %q: error state must not offer a download url", digest)
		}
		if !strings.Contains(info.Error, "sha256") {
			t.Errorf("digest %q: error should mention sha256, got %q", digest, info.Error)
		}
	}
	// Zero/negative size is also refused.
	rel := testRelease(installerAsset("autodark-amd64-installer.exe", 0, testDigest, 1))
	if info := releaseInfoFrom(rel, "2.0.5", "amd64", updateURLPolicy{}); info.State != "error" {
		t.Fatalf("zero size: state = %q, want error", info.State)
	}
}

func TestReleaseInfoFromURLPolicy(t *testing.T) {
	asset := installerAsset("autodark-amd64-installer.exe", 10, testDigest, 1)
	asset.BrowserDownloadURL = "http://github.com/mathangler/auto-dark-mode/releases/download/v2.0.6/autodark-amd64-installer.exe"
	info := releaseInfoFrom(testRelease(asset), "2.0.5", "amd64", updateURLPolicy{})
	if info.State != "error" {
		t.Fatalf("http asset url: state = %q, want error", info.State)
	}
	asset.BrowserDownloadURL = "https://evil.example/autodark-amd64-installer.exe"
	info = releaseInfoFrom(testRelease(asset), "2.0.5", "amd64", updateURLPolicy{})
	if info.State != "error" {
		t.Fatalf("untrusted asset host: state = %q, want error", info.State)
	}
	// A dev-style permissive policy may accept the local test server URL.
	asset.BrowserDownloadURL = "http://127.0.0.1:1234/autodark-amd64-installer.exe"
	info = releaseInfoFrom(testRelease(asset), "2.0.5", "amd64", permissiveTestPolicy())
	if info.State != "available" {
		t.Fatalf("permissive policy: state = %q (%s), want available", info.State, info.Error)
	}
}

func TestReleaseInfoFromVersionStates(t *testing.T) {
	asset := installerAsset("autodark-amd64-installer.exe", 10, testDigest, 1)
	same := testRelease(asset)
	same.TagName = "v2.0.5"
	if info := releaseInfoFrom(same, "2.0.5", "amd64", updateURLPolicy{}); info.State != "uptodate" {
		t.Fatalf("same version: state = %q, want uptodate", info.State)
	}
	older := testRelease(asset)
	older.TagName = "v2.0.4"
	if info := releaseInfoFrom(older, "2.0.5", "amd64", updateURLPolicy{}); info.State != "uptodate" {
		t.Fatalf("older version: state = %q, want uptodate", info.State)
	}
	empty := testRelease(asset)
	empty.TagName = ""
	if info := releaseInfoFrom(empty, "2.0.5", "amd64", updateURLPolicy{}); info.State != "error" {
		t.Fatalf("empty tag: state = %q, want error", info.State)
	}
}

func TestReleaseInfoFromSanitizesReleaseURL(t *testing.T) {
	rel := testRelease(installerAsset("autodark-amd64-installer.exe", 10, testDigest, 1))
	rel.HTMLURL = "javascript:alert(1)"
	info := releaseInfoFrom(rel, "2.0.5", "amd64", updateURLPolicy{})
	if info.ReleaseURL != updateReleasePage {
		t.Fatalf("untrusted html_url was kept: %q", info.ReleaseURL)
	}
}

// --- URL policy / redirects -------------------------------------------------

func TestIsAllowedUpdateURL(t *testing.T) {
	release := updateURLPolicy{}
	cases := []struct {
		url  string
		want bool
	}{
		{"https://github.com/mathangler/auto-dark-mode/releases/download/v2.0.6/x.exe", true},
		{"https://api.github.com/repos/mathangler/auto-dark-mode/releases/latest", true},
		{"https://objects.githubusercontent.com/foo", true},
		{"https://release-assets.githubusercontent.com/foo", true},
		{"https://github.com:443/foo", true},
		{"http://github.com/foo", false},
		{"https://github.com:444/foo", false},
		{"https://evil.example/foo", false},
		{"https://github.com.evil.example/foo", false},
		{"https://evilgithub.com/foo", false},
		{"https://sub.github.com/foo", false},
		{"https://user:pass@github.com/foo", false},
		{"https://github.com@evil.example/foo", false},
		{"ftp://github.com/foo", false},
		{"not a url", false},
	}
	for _, c := range cases {
		u, err := url.Parse(c.url)
		var got bool
		if err == nil {
			got = isAllowedUpdateURL(release, u)
		}
		if got != c.want {
			t.Errorf("isAllowedUpdateURL(release, %q) = %v, want %v", c.url, got, c.want)
		}
	}
	if isAllowedUpdateURL(release, nil) {
		t.Error("nil URL must not be allowed")
	}

	dev := permissiveTestPolicy()
	for _, raw := range []string{"http://127.0.0.1:41234/asset.exe", "https://anything.example/x"} {
		u, _ := url.Parse(raw)
		if !isAllowedUpdateURL(dev, u) {
			t.Errorf("permissive policy must allow %q", raw)
		}
	}
	for _, raw := range []string{"file:///C:/x.exe", "ftp://127.0.0.1/x"} {
		u, _ := url.Parse(raw)
		if isAllowedUpdateURL(dev, u) {
			t.Errorf("permissive policy must still reject non-http(s) %q", raw)
		}
	}
}

func TestUpdateClientRejectsUntrustedRedirect(t *testing.T) {
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("payload"))
	}))
	defer dest.Close()
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL+"/asset.exe", http.StatusFound)
	}))
	defer src.Close()

	// Permissive (dev) client follows the redirect.
	okClient := newUpdateHTTPClient(5*time.Second, permissiveTestPolicy())
	resp, err := okClient.Get(src.URL + "/start")
	if err != nil {
		t.Fatalf("permissive redirect failed: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	// Release policy: the initial request may be a test URL, but the redirect
	// target (127.0.0.1) is not in the allowlist and must be refused.
	strict := newUpdateHTTPClient(5*time.Second, updateURLPolicy{})
	if _, err := strict.Get(src.URL + "/start"); err == nil {
		t.Fatal("expected untrusted redirect to be rejected by CheckRedirect")
	} else if !strings.Contains(err.Error(), "重定向") {
		t.Fatalf("redirect error should mention 重定向, got %v", err)
	}
}

// --- release metadata HTTP path --------------------------------------------

func TestFetchLatestReleaseFromHttptest(t *testing.T) {
	payload := []byte("installer-bytes")
	asset := installerAsset("autodark-amd64-installer.exe", int64(len(payload)), "sha256:"+sha256Hex(payload), 42)
	rel := ghRelease{
		TagName:     "v" + "9.9.9",
		Body:        strings.Repeat("n", 700),
		HTMLURL:     "https://github.com/mathangler/auto-dark-mode/releases/tag/v9.9.9",
		PublishedAt: "2026-12-15T00:00:00Z",
		Assets: []ghAsset{
			installerAsset("autodark.exe", 1, testDigest, 41),
			asset,
		},
	}
	var gotUA, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rel)
	}))
	defer srv.Close()

	policy := permissiveTestPolicy()
	client := newUpdateHTTPClient(5*time.Second, policy)
	info, err := fetchLatestReleaseFrom(srv.URL+"/releases/latest", "2.0.5", client, policy)
	if err != nil {
		t.Fatalf("fetchLatestReleaseFrom: %v", err)
	}
	if info.State != "available" || info.AssetName != "autodark-amd64-installer.exe" || info.AssetDigest != sha256Hex(payload) {
		t.Fatalf("unexpected info: %+v", info)
	}
	if gotUA != "AutoDarkMode/2.0.5" {
		t.Errorf("User-Agent = %q", gotUA)
	}
	if gotAccept != "application/vnd.github+json" {
		t.Errorf("Accept = %q", gotAccept)
	}
	if len([]rune(info.Notes)) > 601 {
		t.Errorf("notes not truncated: %d runes", len([]rune(info.Notes)))
	}

	// A release policy must refuse the local http API before sending a request.
	calls := 0
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer srv2.Close()
	if _, err := fetchLatestReleaseFrom(srv2.URL, "2.0.5", newUpdateHTTPClient(time.Second, updateURLPolicy{}), updateURLPolicy{}); err == nil {
		t.Fatal("untrusted API URL must be rejected")
	}
	if calls != 0 {
		t.Fatalf("untrusted API URL must not be requested (calls=%d)", calls)
	}
}

func TestFetchLatestReleaseFromHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusForbidden)
	}))
	defer srv.Close()
	policy := permissiveTestPolicy()
	if _, err := fetchLatestReleaseFrom(srv.URL, "2.0.5", newUpdateHTTPClient(5*time.Second, policy), policy); err == nil {
		t.Fatal("expected HTTP 403 to be an error")
	}
}

// --- download verification --------------------------------------------------

func TestDownloadAssetSuccess(t *testing.T) {
	tmp := isolateTemp(t)
	payload := bytes.Repeat([]byte("AutoDarkMode-installer-payload-"), 2000)
	digest := sha256Hex(payload)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	info := UpdateInfo{
		State:       "available",
		AssetName:   localInstallerName(),
		AssetURL:    srv.URL + "/" + localInstallerName(),
		Size:        int64(len(payload)),
		AssetDigest: "sha256:" + digest,
	}
	cfg := testDownloadCfg(permissiveTestPolicy(), 1, 3*time.Second)
	var progress []int
	path, err := downloadAsset(context.Background(), cfg, info, func(p int) { progress = append(progress, p) })
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	if hits.Load() != 1 {
		t.Errorf("expected 1 HTTP request, got %d", hits.Load())
	}
	if filepath.Base(path) != localInstallerName() {
		t.Errorf("file name = %q, want fixed ASCII %q", filepath.Base(path), localInstallerName())
	}
	if !strings.HasPrefix(filepath.Base(filepath.Dir(path)), updateTempDirPrefix) {
		t.Errorf("download dir = %q, want prefix %q", filepath.Dir(path), updateTempDirPrefix)
	}
	if !strings.HasPrefix(filepath.Clean(path), filepath.Clean(tmp)) {
		t.Errorf("download %q is not under isolated TMP %q", path, tmp)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read downloaded file: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Error("downloaded bytes differ from served payload")
	}
	if err := verifyUpdateFile(path, digest, int64(len(payload))); err != nil {
		t.Errorf("verifyUpdateFile on fresh download: %v", err)
	}
	if len(progress) == 0 || progress[len(progress)-1] != 100 {
		t.Errorf("progress = %v, want final 100", progress)
	}
	_ = os.RemoveAll(filepath.Dir(path))
}

func countUpdateDirs(t *testing.T, tmp string) int {
	t.Helper()
	ents, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	n := 0
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), updateTempDirPrefix) {
			n++
		}
	}
	return n
}

func TestDownloadAssetSizeMismatch(t *testing.T) {
	for _, c := range []struct {
		name string
		size int64
	}{
		{"shorter than declared", 100},
		{"larger than declared", 20000},
	} {
		t.Run(c.name, func(t *testing.T) {
			tmp := isolateTemp(t)
			payload := bytes.Repeat([]byte("x"), 5000)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(payload)
			}))
			defer srv.Close()
			info := UpdateInfo{
				State:       "available",
				AssetName:   localInstallerName(),
				AssetURL:    srv.URL + "/" + localInstallerName(),
				Size:        c.size,
				AssetDigest: "sha256:" + sha256Hex(payload),
			}
			path, err := downloadAsset(context.Background(), testDownloadCfg(permissiveTestPolicy(), 1, 3*time.Second), info, nil)
			if err == nil {
				t.Fatalf("expected size mismatch error, got path %q", path)
			}
			if path != "" {
				t.Errorf("failed download must not return a path, got %q", path)
			}
			if n := countUpdateDirs(t, tmp); n != 0 {
				t.Errorf("failed download left %d temp directories", n)
			}
		})
	}
}

func TestDownloadAssetHashMismatch(t *testing.T) {
	tmp := isolateTemp(t)
	payload := bytes.Repeat([]byte("y"), 4096)
	wrongDigest := sha256Hex([]byte("something else"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	info := UpdateInfo{
		State:       "available",
		AssetName:   localInstallerName(),
		AssetURL:    srv.URL + "/" + localInstallerName(),
		Size:        int64(len(payload)),
		AssetDigest: "sha256:" + wrongDigest,
	}
	path, err := downloadAsset(context.Background(), testDownloadCfg(permissiveTestPolicy(), 1, 3*time.Second), info, nil)
	if err == nil {
		t.Fatalf("expected sha256 mismatch, got path %q", path)
	}
	if !strings.Contains(err.Error(), "sha256") {
		t.Errorf("error should mention sha256, got %v", err)
	}
	if n := countUpdateDirs(t, tmp); n != 0 {
		t.Errorf("failed download left %d temp directories", n)
	}
}

func TestDownloadAssetRejectsUntrustedURL(t *testing.T) {
	isolateTemp(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()
	payload := []byte("payload")
	info := UpdateInfo{
		State:       "available",
		AssetName:   localInstallerName(),
		AssetURL:    srv.URL + "/" + localInstallerName(), // http://127.0.0.1:... is not trusted in release builds
		Size:        int64(len(payload)),
		AssetDigest: "sha256:" + sha256Hex(payload),
	}
	cfg := testDownloadCfg(updateURLPolicy{}, 1, 2*time.Second)
	if _, err := downloadAsset(context.Background(), cfg, info, nil); err == nil {
		t.Fatal("expected untrusted URL rejection")
	}
	if hits.Load() != 0 {
		t.Fatalf("untrusted URL must not be requested (hits=%d)", hits.Load())
	}
}

func TestDownloadAssetRetriesThenSucceeds(t *testing.T) {
	isolateTemp(t)
	payload := bytes.Repeat([]byte("retry-payload"), 1000)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "try again", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	info := UpdateInfo{
		State:       "available",
		AssetName:   localInstallerName(),
		AssetURL:    srv.URL + "/" + localInstallerName(),
		Size:        int64(len(payload)),
		AssetDigest: "sha256:" + sha256Hex(payload),
	}
	cfg := testDownloadCfg(permissiveTestPolicy(), 2, 3*time.Second)
	var progress []int
	path, err := downloadAsset(context.Background(), cfg, info, func(p int) { progress = append(progress, p) })
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2 (one failure + one success)", hits.Load())
	}
	sawReset := false
	for _, p := range progress {
		if p == 0 {
			sawReset = true
		}
	}
	if !sawReset {
		t.Errorf("progress after a failed attempt should be reset to 0, got %v", progress)
	}
	if progress[len(progress)-1] != 100 {
		t.Errorf("final progress = %d, want 100", progress[len(progress)-1])
	}
	_ = os.RemoveAll(filepath.Dir(path))
}

func TestDownloadAssetAttemptTimeout(t *testing.T) {
	tmp := isolateTemp(t)
	payload := []byte("slow-payload")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(1500 * time.Millisecond):
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()
	info := UpdateInfo{
		State:       "available",
		AssetName:   localInstallerName(),
		AssetURL:    srv.URL + "/" + localInstallerName(),
		Size:        int64(len(payload)),
		AssetDigest: "sha256:" + sha256Hex(payload),
	}
	cfg := testDownloadCfg(permissiveTestPolicy(), 1, 120*time.Millisecond)
	start := time.Now()
	if _, err := downloadAsset(context.Background(), cfg, info, nil); err == nil {
		t.Fatal("expected attempt timeout error")
	}
	if elapsed := time.Since(start); elapsed > 1200*time.Millisecond {
		t.Errorf("attempt timeout took %v; the per-attempt context does not bound a stalled read", elapsed)
	}
	if n := countUpdateDirs(t, tmp); n != 0 {
		t.Errorf("timed-out download left %d temp directories", n)
	}
}

func TestDownloadAssetOverallContextCancel(t *testing.T) {
	isolateTemp(t)
	payload := []byte("payload")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(1500 * time.Millisecond):
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()
	info := UpdateInfo{
		State:       "available",
		AssetName:   localInstallerName(),
		AssetURL:    srv.URL + "/" + localInstallerName(),
		Size:        int64(len(payload)),
		AssetDigest: "sha256:" + sha256Hex(payload),
	}
	// The overall context is shorter than the per-attempt timeout: the overall
	// budget must win (this is the 10-minute production budget in miniature).
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	cfg := testDownloadCfg(permissiveTestPolicy(), 2, 5*time.Second)
	start := time.Now()
	if _, err := downloadAsset(ctx, cfg, info, nil); err == nil {
		t.Fatal("expected overall context cancellation error")
	}
	if elapsed := time.Since(start); elapsed > 1200*time.Millisecond {
		t.Errorf("overall context cancel took %v", elapsed)
	}
}

// --- helper script / result marker -----------------------------------------

func TestBuildHelperScriptIsASCIIAndPathFree(t *testing.T) {
	script := buildHelperScript(localInstallerName())
	for i := 0; i < len(script); i++ {
		if script[i] >= 0x80 {
			t.Fatalf("helper script contains non-ASCII byte 0x%02x at offset %d (cmd.exe uses the OEM code page)", script[i], i)
		}
	}
	if !strings.Contains(script, "\r\n") {
		t.Error("helper script must use CRLF line endings")
	}
	// No absolute path may be embedded: the script runs from a directory whose
	// path (and %TEMP%) can contain non-ASCII characters.
	if regexp.MustCompile(`(?i)[a-z]:\\`).MatchString(script) {
		t.Errorf("helper script embeds a drive-letter absolute path:\n%s", script)
	}
	if strings.Contains(script, os.TempDir()) {
		t.Errorf("helper script embeds os.TempDir() = %q", os.TempDir())
	}
	wants := []string{
		`set "LOG=%TEMP%\` + updateHelperLogName + `"`,
		`set "RESULT=%TEMP%\` + updateHelperResultName + `"`,
		`"%SystemRoot%\System32\ping.exe" -n 3 127.0.0.1 >nul`,
		`"%~dp0` + localInstallerName() + `" /S`,
		`set "RC=%ERRORLEVEL%"`,
		`echo [%date% %time%] installer exit %RC% >> "%LOG%"`,
		`>"%RESULT%" echo %RC%`,
		`if not "%RC%"=="0"`,
		`Auto Dark Mode.lnk`,
		`%LOCALAPPDATA%\Programs\Auto Dark Mode\autodark.exe`,
		`del "%~f0"`,
	}
	for _, w := range wants {
		if !strings.Contains(script, w) {
			t.Errorf("helper script is missing %q\n%s", w, script)
		}
	}
}

func TestBuildHelperScriptQuotesAndLeadingRedirect(t *testing.T) {
	script := buildHelperScript("autodark-amd64-installer.exe")
	// Helpers used by tests where the exact architecture name matters only
	// structurally: the installer path must be quoted and relative to %~dp0.
	if !strings.Contains(script, `"%~dp0autodark-amd64-installer.exe" /S`) {
		t.Errorf("installer invocation not found/quoted:\n%s", script)
	}
	// `echo %RC%>file` would be parsed as a handle redirection when RC is a
	// digit, so the result marker must be written with a leading redirect.
	if strings.Contains(script, `echo %RC%>"%RESULT%"`) || strings.Contains(script, `echo 0>"%RESULT%"`) {
		t.Errorf("helper script uses the unsafe trailing-redirection form:\n%s", script)
	}
	if !strings.Contains(script, `>"%RESULT%" echo 0`) || !strings.Contains(script, `>"%RESULT%" echo %RC%`) {
		t.Errorf("helper script must use leading redirection for the result marker:\n%s", script)
	}
}

// TestHelperScriptRunsFromChineseTempPath executes the real generated helper
// with cmd.exe while TEMP/TMP/%~dp0 all contain non-ASCII (Chinese) characters
// and spaces. A stub "installer" exits with code 66. This is the encoding
// regression test for the old UTF-8 .cmd bug: the script text is pure ASCII,
// so cmd's OEM code page never sees a non-ASCII byte; only environment
// expansion / %~dp0 carries the Unicode path. APPDATA/LOCALAPPDATA point at
// empty temp dirs so the real installed app is never launched.
func TestHelperScriptRunsFromChineseTempPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("cmd.exe helper only runs on Windows")
	}
	if testing.Short() {
		t.Skip("builds a stub installer; skipped in -short mode")
	}
	goExe, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH; skipping end-to-end helper test")
	}

	dir := filepath.Join(t.TempDir(), "中文 用户", updateTempDirPrefix+"e2e")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(src, []byte("package main\n\nimport \"os\"\n\nfunc main() { os.Exit(66) }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	installer := filepath.Join(dir, localInstallerName())
	build := exec.Command(goExe, "build", "-o", installer, src)
	build.Dir = srcDir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build stub installer: %v\n%s", err, out)
	}
	helper := filepath.Join(dir, updateHelperName)
	if err := os.WriteFile(helper, []byte(buildHelperScript(localInstallerName())), 0o600); err != nil {
		t.Fatal(err)
	}

	tempBase := filepath.Join(t.TempDir(), "临时 目录")
	if err := os.MkdirAll(tempBase, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeAppData := filepath.Join(t.TempDir(), "appdata")
	env := make([]string, 0, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		key := strings.ToUpper(strings.SplitN(kv, "=", 2)[0])
		switch key {
		case "TEMP", "TMP", "APPDATA", "LOCALAPPDATA":
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"TEMP="+tempBase,
		"TMP="+tempBase,
		"APPDATA="+fakeAppData,
		"LOCALAPPDATA="+fakeAppData,
	)

	cmd := exec.Command("cmd.exe", "/C", helper)
	cmd.Env = env
	// The helper is fire-and-forget in production (started detached), so its
	// own exit code is not what's being verified here; the markers it writes
	// are. Keep the output for diagnostics.
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Logf("helper cmd exited with %v (production ignores the helper's own exit code); output: %s", err, out)
	}

	rcBytes, err := os.ReadFile(filepath.Join(tempBase, updateHelperResultName))
	if err != nil {
		t.Fatalf("result marker was not written to the Chinese %%TEMP%% path: %v", err)
	}
	if got := strings.TrimSpace(string(rcBytes)); got != "66" {
		t.Errorf("result marker = %q, want 66", got)
	}
	logBytes, err := os.ReadFile(filepath.Join(tempBase, updateHelperLogName))
	if err != nil {
		t.Fatalf("log was not written to the Chinese %%TEMP%% path: %v", err)
	}
	logText := string(logBytes)
	for _, want := range []string{"installer exit 66", "installer failed rc=66"} {
		if !strings.Contains(logText, want) {
			t.Errorf("log missing %q:\n%s", want, logText)
		}
	}
	if _, err := os.Stat(helper); !os.IsNotExist(err) {
		t.Errorf("helper script did not delete itself at the end")
	}
}

func TestConsumeUpdateHelperResult(t *testing.T) {
	isolateTemp(t)
	rc, ok := consumeUpdateHelperResult()
	if ok || rc != 0 {
		t.Fatalf("no marker: rc=%d ok=%v, want 0,false", rc, ok)
	}
	for _, c := range []struct {
		content string
		rc      int
		ok      bool
	}{
		{"66\r\n", 66, true},
		{"0\n", 0, true},
		{"  7  ", 7, true},
		{"garbage", 0, false},
		{"", 0, false},
	} {
		if err := os.WriteFile(updateHelperResultPath(), []byte(c.content), 0o600); err != nil {
			t.Fatalf("write marker: %v", err)
		}
		gotRC, gotOK := consumeUpdateHelperResult()
		if gotRC != c.rc || gotOK != c.ok {
			t.Errorf("marker %q: got rc=%d ok=%v, want %d,%v", c.content, gotRC, gotOK, c.rc, c.ok)
		}
		if _, err := os.Stat(updateHelperResultPath()); !os.IsNotExist(err) {
			t.Errorf("marker %q was not consumed/removed", c.content)
		}
	}
}

// --- verify / remove helpers ------------------------------------------------

func TestVerifyUpdateFile(t *testing.T) {
	dir := t.TempDir()
	good := []byte("expected-content")
	path := filepath.Join(dir, "installer.bin")
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyUpdateFile(path, sha256Hex(good), int64(len(good))); err != nil {
		t.Errorf("valid file rejected: %v", err)
	}
	if err := verifyUpdateFile(path, sha256Hex(good), int64(len(good))+1); err == nil {
		t.Error("wrong size accepted")
	}
	if err := verifyUpdateFile(path, sha256Hex([]byte("different-content!!")), int64(len(good))); err == nil {
		t.Error("wrong digest accepted")
	}
	if err := verifyUpdateFile(filepath.Join(dir, "missing.bin"), sha256Hex(good), int64(len(good))); err == nil {
		t.Error("missing file accepted")
	}
	if err := verifyUpdateFile(dir, sha256Hex(good), int64(len(good))); err == nil {
		t.Error("directory accepted as installer file")
	}
	if err := verifyUpdateFile(path, sha256Hex(good), 0); err == nil {
		t.Error("zero expected size accepted")
	}
}

func TestRemoveDownloadedUpdateScope(t *testing.T) {
	isolateTemp(t)
	tmpRoot := os.TempDir()
	ours := filepath.Join(tmpRoot, updateTempDirPrefix+"unit")
	if err := os.MkdirAll(ours, 0o700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(ours, localInstallerName())
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeDownloadedUpdate(f)
	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Errorf("our unique temp directory should be removed, stat err=%v", err)
	}

	// A same-named directory outside %TEMP% must only lose the single file,
	// never its directory contents.
	outside := filepath.Join(t.TempDir(), updateTempDirPrefix+"keep")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	f2 := filepath.Join(outside, localInstallerName())
	sibling := filepath.Join(outside, "unrelated.txt")
	if err := os.WriteFile(f2, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sibling, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	removeDownloadedUpdate(f2)
	if _, err := os.Stat(f2); !os.IsNotExist(err) {
		t.Errorf("installer file should be removed")
	}
	if _, err := os.Stat(sibling); err != nil {
		t.Errorf("unrelated file outside %%TEMP%% must survive: %v", err)
	}
}

// --- state machine ----------------------------------------------------------

func TestCheckForUpdateKeepsReadyState(t *testing.T) {
	saveUpdateGlobals(t)
	fp := filepath.Join(t.TempDir(), "autodark-amd64-installer.exe")
	if err := os.WriteFile(fp, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	assetURL := "https://github.com/mathangler/auto-dark-mode/releases/download/v9.9.9/" + localInstallerName()
	ready := UpdateInfo{
		State:       "ready",
		Current:     Version,
		Latest:      "9.9.9",
		AssetName:   localInstallerName(),
		AssetURL:    assetURL,
		AssetID:     7,
		Size:        1234,
		AssetDigest: testDigest,
		Progress:    100,
		filePath:    fp,
	}
	fresh := UpdateInfo{
		State:       "available",
		Current:     Version,
		Latest:      "9.9.9",
		AssetName:   localInstallerName(),
		AssetURL:    assetURL,
		AssetID:     7,
		Size:        1234,
		AssetDigest: testDigest,
	}

	// 1) Same release + same asset bytes: the downloaded package stays ready.
	setUpdateCurrentForTest(ready)
	updateBusy = false
	fetchLatestReleaseFn = func(cur string) (UpdateInfo, error) { return fresh, nil }
	a := &App{}
	out, err := a.CheckForUpdate()
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if out.State != "ready" || out.filePath != fp || out.Progress != 100 {
		t.Fatalf("ready state was lost after check: %+v", out)
	}
	if _, busy := updateSnapshot(); busy {
		t.Fatal("updateBusy not reset after CheckForUpdate")
	}

	// 2) Same version but different asset digest (re-uploaded asset): the old
	// download must NOT be treated as current.
	changed := fresh
	changed.AssetDigest = strings.Repeat("a", 64)
	fetchLatestReleaseFn = func(cur string) (UpdateInfo, error) { return changed, nil }
	out, err = a.CheckForUpdate()
	if err != nil {
		t.Fatalf("CheckForUpdate (changed digest): %v", err)
	}
	if out.State != "available" || out.filePath != "" {
		t.Fatalf("changed digest should require a re-download, got %+v", out)
	}

	// 3) A failed check while ready keeps the downloaded package installable.
	setUpdateCurrentForTest(ready)
	fetchLatestReleaseFn = func(cur string) (UpdateInfo, error) { return UpdateInfo{}, errors.New("offline") }
	out, err = a.CheckForUpdate()
	if err == nil {
		t.Fatal("expected the offline error to be returned")
	}
	if out.State != "ready" || out.filePath != fp {
		t.Fatalf("failed check discarded the ready download: %+v", out)
	}
	if _, busy := updateSnapshot(); busy {
		t.Fatal("updateBusy not reset after failed CheckForUpdate")
	}
}

func TestCheckForUpdateBusyDoesNotDisturbState(t *testing.T) {
	saveUpdateGlobals(t)
	setUpdateCurrentForTest(UpdateInfo{State: "downloading", Current: Version, Progress: 42, Latest: "9.9.9"})
	updateBusy = true
	called := false
	fetchLatestReleaseFn = func(cur string) (UpdateInfo, error) {
		called = true
		return UpdateInfo{State: "available"}, nil
	}
	a := &App{}
	out, err := a.CheckForUpdate()
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if called {
		t.Fatal("fetch must not run while another update operation is busy")
	}
	if out.State != "downloading" || out.Progress != 42 {
		t.Fatalf("busy check disturbed state: %+v", out)
	}
	if _, busy := updateSnapshot(); !busy {
		t.Fatal("busy flag was cleared by a skipped check")
	}
}

func TestDownloadUpdateFailureResetsBusyAndState(t *testing.T) {
	saveUpdateGlobals(t)
	setUpdateCurrentForTest(UpdateInfo{
		State:       "available",
		Current:     Version,
		Latest:      "9.9.9",
		AssetName:   localInstallerName(),
		AssetURL:    "https://github.com/mathangler/auto-dark-mode/releases/download/v9.9.9/" + localInstallerName(),
		Size:        100,
		AssetDigest: testDigest,
	})
	downloadAssetFn = func(ctx context.Context, cfg downloadConfig, info UpdateInfo, onProgress func(int)) (string, error) {
		onProgress(30)
		return "", errors.New("simulated network failure")
	}
	a := &App{}
	if err := a.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate start: %v", err)
	}
	waitUntil(t, "download goroutine to finish", func() bool {
		_, busy := updateSnapshot()
		return !busy
	})
	info := a.GetUpdateInfo()
	if info.State != "error" || !strings.Contains(info.Error, "simulated network failure") {
		t.Fatalf("state after failed download = %q error=%q", info.State, info.Error)
	}
	if info.Progress != 0 || info.filePath != "" {
		t.Fatalf("failed download left progress=%d filePath=%q", info.Progress, info.filePath)
	}
	// A failed download must leave the updater usable again: retry allowed.
	if info.AssetURL == "" {
		t.Fatal("failed download cleared the asset URL unexpectedly")
	}
}

func TestDownloadUpdateSuccessSetsReady(t *testing.T) {
	saveUpdateGlobals(t)
	setUpdateCurrentForTest(UpdateInfo{
		State:       "available",
		Current:     Version,
		Latest:      "9.9.9",
		AssetName:   localInstallerName(),
		AssetURL:    "https://github.com/mathangler/auto-dark-mode/releases/download/v9.9.9/" + localInstallerName(),
		Size:        100,
		AssetDigest: testDigest,
	})
	wantPath := filepath.Join(t.TempDir(), localInstallerName())
	downloadAssetFn = func(ctx context.Context, cfg downloadConfig, info UpdateInfo, onProgress func(int)) (string, error) {
		onProgress(50)
		return wantPath, nil
	}
	a := &App{}
	if err := a.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate start: %v", err)
	}
	waitUntil(t, "download goroutine to finish", func() bool {
		_, busy := updateSnapshot()
		return !busy
	})
	info := a.GetUpdateInfo()
	if info.State != "ready" || info.Progress != 100 || info.filePath != wantPath {
		t.Fatalf("state after successful download = %+v", info)
	}
}

func TestDownloadUpdateIgnoresWrongState(t *testing.T) {
	saveUpdateGlobals(t)
	called := false
	downloadAssetFn = func(ctx context.Context, cfg downloadConfig, info UpdateInfo, onProgress func(int)) (string, error) {
		called = true
		return "", nil
	}
	for _, st := range []string{"ready", "downloading", "error", "installing"} {
		setUpdateCurrentForTest(UpdateInfo{State: st, Current: Version, filePath: "x"})
		updateBusy = false
		a := &App{}
		if err := a.DownloadUpdate(); err != nil {
			t.Fatalf("state %q: DownloadUpdate returned %v", st, err)
		}
		if called {
			t.Fatalf("state %q: download must not start", st)
		}
	}
}

func TestInstallUpdateRequiresReady(t *testing.T) {
	saveUpdateGlobals(t)
	a := &App{}
	for _, st := range []string{"available", "error", "downloading", "idle", "uptodate"} {
		setUpdateCurrentForTest(UpdateInfo{State: st, Current: Version, filePath: "C:\\does-not-matter.exe"})
		updateBusy = false
		if err := a.InstallUpdate(); err == nil {
			t.Errorf("state %q: InstallUpdate should refuse", st)
		}
		if _, busy := updateSnapshot(); busy {
			t.Errorf("state %q: refused install must not leave updateBusy set", st)
		}
	}
	// busy (a download in flight) must also refuse even if state sneaked to ready.
	setUpdateCurrentForTest(UpdateInfo{State: "ready", Current: Version, filePath: "x"})
	updateBusy = true
	if err := a.InstallUpdate(); err == nil {
		t.Error("busy updater must refuse InstallUpdate")
	}
}

func TestInstallUpdateRejectsTamperedFile(t *testing.T) {
	tmp := isolateTemp(t)
	saveUpdateGlobals(t)
	dir := filepath.Join(tmp, updateTempDirPrefix+"tamper")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, localInstallerName())
	expected := []byte("expected-content") // 16 bytes
	tampered := []byte("tampered-content") // same length, different hash
	if len(expected) != len(tampered) {
		t.Fatalf("test fixture lengths differ: %d vs %d", len(expected), len(tampered))
	}
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	setUpdateCurrentForTest(UpdateInfo{
		State:       "ready",
		Current:     Version,
		Latest:      "9.9.9",
		AssetName:   localInstallerName(),
		AssetURL:    "https://github.com/x/" + localInstallerName(),
		Size:        int64(len(expected)),
		AssetDigest: "sha256:" + sha256Hex(expected),
		Progress:    100,
		filePath:    path,
	})
	updateBusy = false
	a := &App{}
	err := a.InstallUpdate()
	if err == nil {
		t.Fatal("tampered installer was accepted")
	}
	if !strings.Contains(err.Error(), "校验失败") {
		t.Errorf("error should say verification failed, got %v", err)
	}
	info := a.GetUpdateInfo()
	if info.State != "error" || info.filePath != "" {
		t.Fatalf("state after tampered install = %q filePath=%q", info.State, info.filePath)
	}
	if _, busy := updateSnapshot(); busy {
		t.Fatal("updateBusy not reset after failed verification")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("tampered download directory should have been deleted, stat err=%v", err)
	}
}

func TestInstallUpdateMissingFile(t *testing.T) {
	isolateTemp(t)
	saveUpdateGlobals(t)
	path := filepath.Join(os.TempDir(), updateTempDirPrefix+"missing", localInstallerName())
	setUpdateCurrentForTest(UpdateInfo{
		State:       "ready",
		Current:     Version,
		Latest:      "9.9.9",
		AssetName:   localInstallerName(),
		Size:        10,
		AssetDigest: "sha256:" + testDigest,
		filePath:    path,
	})
	updateBusy = false
	a := &App{}
	if err := a.InstallUpdate(); err == nil {
		t.Fatal("missing installer was accepted")
	}
	info := a.GetUpdateInfo()
	if info.State != "error" || info.filePath != "" {
		t.Fatalf("state after missing installer = %q filePath=%q", info.State, info.filePath)
	}
}

// TestAutoCheckHelperFailureMarker documents the marker semantics the helper
// relies on: an exit code other than 0 is preserved for the relaunched app.
func TestUpdateHelperMarkerSemantics(t *testing.T) {
	isolateTemp(t)
	// Simulate the helper's final write after a failed installer run.
	if err := os.WriteFile(updateHelperResultPath(), []byte("66\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, ok := consumeUpdateHelperResult()
	if !ok || rc != 66 {
		t.Fatalf("failure marker not consumed correctly: rc=%d ok=%v", rc, ok)
	}
	// A successful run writes 0 and is not a failure.
	if err := os.WriteFile(updateHelperResultPath(), []byte("0\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, ok = consumeUpdateHelperResult()
	if !ok || rc != 0 {
		t.Fatalf("success marker not consumed correctly: rc=%d ok=%v", rc, ok)
	}
}

func TestSurfaceUpdateHelperFailure(t *testing.T) {
	isolateTemp(t)
	saveUpdateGlobals(t)
	setUpdateCurrentForTest(UpdateInfo{State: "idle", Current: Version})
	a := &App{}

	// No marker: nothing to surface, state untouched.
	if a.surfaceUpdateHelperFailure() {
		t.Fatal("no marker must not surface a failure")
	}
	if info := a.GetUpdateInfo(); info.State != "idle" {
		t.Fatalf("state changed without a marker: %+v", info)
	}

	// Exit code 0 from a successful installer: consumed, not an error.
	if err := os.WriteFile(updateHelperResultPath(), []byte("0\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if a.surfaceUpdateHelperFailure() {
		t.Fatal("exit code 0 must not be treated as a failure")
	}

	// Non-zero exit code from the installer: visible error, marker consumed.
	if err := os.WriteFile(updateHelperResultPath(), []byte("66\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !a.surfaceUpdateHelperFailure() {
		t.Fatal("non-zero exit code was not surfaced")
	}
	info := a.GetUpdateInfo()
	if info.State != "error" || !strings.Contains(info.Error, "66") {
		t.Fatalf("failure state = %q error=%q, want error mentioning 66", info.State, info.Error)
	}
	if _, err := os.Stat(updateHelperResultPath()); !os.IsNotExist(err) {
		t.Errorf("failure marker was not consumed")
	}
	// Once consumed, a second call does nothing.
	if a.surfaceUpdateHelperFailure() {
		t.Fatal("already-consumed failure marker surfaced twice")
	}
}
