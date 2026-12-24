// Package update checks GitHub Releases for newer 42-cli versions and performs
// SHA256-verified atomic self-updates of the running binary.
package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIBase      = "https://api.github.com"
	defaultRepo         = "emreakdik/42-cli"
	checkInterval       = 12 * time.Hour
	failedCheckInterval = time.Hour // wait after a failed passive check
	maxArchiveBytes     = 64 << 20  // 64 MB safety cap
	maxChecksumBytes    = 1 << 20   // 1 MB safety cap
	cacheFileName       = "update_check.json"
)

// Release describes a GitHub release returned by /repos/:owner/:repo/releases/latest.
type Release struct {
	TagName string         `json:"tag_name"`
	HTMLURL string         `json:"html_url"`
	Assets  []ReleaseAsset `json:"assets"`
}

// ReleaseAsset describes one downloadable file attached to a GitHub release.
type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// CheckState is persisted in ~/.cache/42-cli/update_check.json to avoid hitting GitHub on every command.
type CheckState struct {
	CheckedAt     time.Time `json:"checked_at"`
	LatestVersion string    `json:"latest_version"`
	ReleaseURL    string    `json:"release_url"`
	DeclinedTag   string    `json:"declined_tag,omitempty"`
	DeclinedAt    time.Time `json:"declined_at,omitempty"`
	FailedAt      time.Time `json:"failed_at,omitempty"` // last passive check that got no answer
}

// CheckResult summarizes an update check.
type CheckResult struct {
	CurrentVersion string
	LatestVersion  string
	ReleaseURL     string
	UpdateAvail    bool
	Release        *Release
}

// Updater checks GitHub Releases and replaces the current executable atomically.
type Updater struct {
	APIBase    string
	Repo       string
	CacheDir   string
	HTTPClient *http.Client
	GOOS       string
	GOARCH     string
	Now        func() time.Time
}

// NewUpdater constructs an Updater configured for emreakdik/42-cli.
func NewUpdater(cacheDir string) *Updater {
	return &Updater{
		APIBase:    defaultAPIBase,
		Repo:       defaultRepo,
		CacheDir:   cacheDir,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		Now:        time.Now,
	}
}

func (u *Updater) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

func (u *Updater) httpClient() *http.Client {
	if u.HTTPClient != nil {
		return u.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (u *Updater) cachePath() string {
	if strings.TrimSpace(u.CacheDir) == "" {
		return ""
	}
	return filepath.Join(u.CacheDir, cacheFileName)
}

// LoadState reads the cached update check state, returning nil if absent or unreadable.
func (u *Updater) LoadState() *CheckState {
	p := u.cachePath()
	if p == "" {
		return nil
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var st CheckState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil
	}
	return &st
}

// SaveState writes the update check state to the cache directory.
func (u *Updater) SaveState(st *CheckState) error {
	p := u.cachePath()
	if p == "" || st == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o600)
}

// RecordDeclined remembers that the user declined updating to tag so we don't nag on every command.
func (u *Updater) RecordDeclined(tag string) {
	st := u.LoadState()
	if st == nil {
		st = &CheckState{CheckedAt: u.now()}
	}
	st.DeclinedTag = tag
	st.DeclinedAt = u.now()
	_ = u.SaveState(st)
}

// CheckLatest fetches the latest GitHub Release directly (bypassing the 12h check cache).
func (u *Updater) CheckLatest(ctx context.Context, currentVersion string) (*CheckResult, error) {
	rel, err := u.fetchLatestRelease(ctx)
	if err != nil {
		return nil, err
	}

	st := u.LoadState()
	if st == nil {
		st = &CheckState{}
	}
	st.CheckedAt = u.now()
	st.FailedAt = time.Time{}
	st.LatestVersion = rel.TagName
	st.ReleaseURL = rel.HTMLURL
	_ = u.SaveState(st)

	return &CheckResult{
		CurrentVersion: currentVersion,
		LatestVersion:  rel.TagName,
		ReleaseURL:     rel.HTMLURL,
		UpdateAvail:    IsNewer(currentVersion, rel.TagName),
		Release:        rel,
	}, nil
}

// CheckPassive returns an available update using the 12h cache (fetching once with a short
// timeout when stale). It returns nil if no update is available, if the current binary is a
// dev build, or if the user recently declined this version.
func (u *Updater) CheckPassive(ctx context.Context, currentVersion string) *CheckResult {
	if IsDevVersion(currentVersion) {
		return nil
	}

	now := u.now()
	st := u.LoadState()
	if st != nil && now.Sub(st.CheckedAt) < checkInterval && st.LatestVersion != "" {
		if !IsNewer(currentVersion, st.LatestVersion) {
			return nil
		}
		if st.DeclinedTag == st.LatestVersion && now.Sub(st.DeclinedAt) < checkInterval {
			return nil
		}
		return &CheckResult{
			CurrentVersion: currentVersion,
			LatestVersion:  st.LatestVersion,
			ReleaseURL:     st.ReleaseURL,
			UpdateAvail:    true,
		}
	}

	if st != nil && now.Sub(st.FailedAt) < failedCheckInterval {
		return nil // offline or blocked: do not hold up every command
	}

	shortCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	res, err := u.CheckLatest(shortCtx, currentVersion)
	if err != nil {
		if ctx.Err() == nil { // not canceled by the user
			if st == nil {
				st = &CheckState{}
			}
			st.FailedAt = now
			_ = u.SaveState(st)
		}
		return nil
	}
	if !res.UpdateAvail {
		return nil
	}
	if st != nil && st.DeclinedTag == res.LatestVersion && now.Sub(st.DeclinedAt) < checkInterval {
		return nil
	}
	return res
}

// Apply downloads the matching release archive, verifies its SHA256 checksum against
// checksums.txt, extracts the intra binary, and atomically replaces execPath.
func (u *Updater) Apply(ctx context.Context, rel *Release, execPath string) error {
	if rel == nil {
		var err error
		rel, err = u.fetchLatestRelease(ctx)
		if err != nil {
			return err
		}
	}
	if strings.TrimSpace(execPath) == "" {
		var err error
		execPath, err = ResolveExecutablePath()
		if err != nil {
			return err
		}
	}

	archiveName := fmt.Sprintf("42-cli_%s_%s.tar.gz", u.GOOS, u.GOARCH)
	archiveURL := findAssetURL(rel.Assets, archiveName)
	checksumURL := findAssetURL(rel.Assets, "checksums.txt")
	if archiveURL == "" {
		return fmt.Errorf("release %s does not include an asset for %s/%s (%s)", rel.TagName, u.GOOS, u.GOARCH, archiveName)
	}
	if checksumURL == "" {
		return fmt.Errorf("release %s is missing checksums.txt", rel.TagName)
	}

	checksumRaw, err := u.downloadBytes(ctx, checksumURL, maxChecksumBytes)
	if err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}
	expectedHash, err := lookupChecksum(checksumRaw, archiveName)
	if err != nil {
		return err
	}

	archiveRaw, err := u.downloadBytes(ctx, archiveURL, maxArchiveBytes)
	if err != nil {
		return fmt.Errorf("download %s: %w", archiveName, err)
	}

	sum := sha256.Sum256(archiveRaw)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", archiveName, expectedHash, actualHash)
	}

	binBytes, err := extractBinaryFromTarGz(archiveRaw, "intra")
	if err != nil {
		return err
	}

	if err := atomicReplaceFile(execPath, binBytes, 0o755); err != nil {
		return err
	}

	st := u.LoadState()
	if st == nil {
		st = &CheckState{}
	}
	st.CheckedAt = u.now()
	st.FailedAt = time.Time{}
	st.LatestVersion = rel.TagName
	st.ReleaseURL = rel.HTMLURL
	st.DeclinedTag = ""
	_ = u.SaveState(st)
	return nil
}

// ResolveExecutablePath returns the symlink-resolved path of the running intra binary.
func ResolveExecutablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate current executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved, nil
	}
	return p, nil
}

func (u *Updater) fetchLatestRelease(ctx context.Context) (*Release, error) {
	base := strings.TrimRight(u.APIBase, "/")
	if base == "" {
		base = defaultAPIBase
	}
	repo := strings.TrimSpace(u.Repo)
	if repo == "" {
		repo = defaultRepo
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", base, repo)
	raw, err := u.downloadBytes(ctx, endpoint, maxChecksumBytes)
	if err != nil {
		return nil, fmt.Errorf("check latest release: %w", err)
	}
	var rel Release
	if err := json.Unmarshal(raw, &rel); err != nil {
		return nil, fmt.Errorf("decode latest release: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return nil, errors.New("latest release response missing tag_name")
	}
	return &rel, nil
}

func (u *Updater) downloadBytes(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "42-cli-updater")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := u.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("response exceeded %d bytes", maxBytes)
	}
	return data, nil
}

func findAssetURL(assets []ReleaseAsset, name string) string {
	for _, a := range assets {
		if a.Name == name {
			return a.BrowserDownloadURL
		}
	}
	return ""
}

func lookupChecksum(checksumData []byte, targetName string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(checksumData))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == targetName {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("checksum entry not found for %s", targetName)
}

func extractBinaryFromTarGz(archive []byte, binaryName string) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("open gzip archive: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read tar archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) == binaryName {
			data, rErr := io.ReadAll(io.LimitReader(tr, maxArchiveBytes))
			if rErr != nil {
				return nil, fmt.Errorf("extract %s: %w", binaryName, rErr)
			}
			return data, nil
		}
	}
	return nil, fmt.Errorf("binary %q not found in release archive", binaryName)
}

func atomicReplaceFile(targetPath string, content []byte, mode os.FileMode) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".intra-update-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s (check write permissions): %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write updated binary: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod updated binary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close updated binary: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("replace %s: %w", targetPath, err)
	}
	cleanup = false
	return nil
}

// IsDevVersion reports whether v looks like an unreleased local build (e.g. "dev" or git-describe dirty).
func IsDevVersion(v string) bool {
	s := strings.TrimSpace(v)
	return s == "" || s == "dev" || strings.Contains(s, "-dirty") || strings.Contains(s, "-g")
}

// IsNewer reports whether latest is strictly newer than current using semver major.minor.patch comparison.
func IsNewer(current, latest string) bool {
	cur, okC := parseSemver(current)
	lat, okL := parseSemver(latest)
	if !okC || !okL {
		return false
	}
	for i := 0; i < 3; i++ {
		if lat[i] != cur[i] {
			return lat[i] > cur[i]
		}
	}
	return false
}

func parseSemver(v string) ([3]int, bool) {
	var out [3]int
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
