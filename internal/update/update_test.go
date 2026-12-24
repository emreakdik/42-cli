package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIsNewerAndDevVersion(t *testing.T) {
	tests := []struct {
		current string
		latest  string
		want    bool
	}{
		{"v0.1.2", "v0.1.3", true},
		{"v0.1.2", "v0.2.0", true},
		{"v0.1.9", "v0.1.10", true},
		{"0.1.2", "v0.2.0", true},
		{"v0.2.0", "v0.2.0", false},
		{"v0.2.1", "v0.2.0", false},
		{"dev", "v0.2.0", false},
		{"v0.1.2", "invalid", false},
	}
	for _, tc := range tests {
		if got := IsNewer(tc.current, tc.latest); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.current, tc.latest, got, tc.want)
		}
	}

	if !IsDevVersion("dev") || !IsDevVersion("v0.1.2-dirty") || !IsDevVersion("v0.1.2-4-gb875518") {
		t.Error("expected dev/dirty/git-describe versions to be detected as dev")
	}
	if IsDevVersion("v0.2.0") || IsDevVersion("0.1.2") {
		t.Error("expected clean release tags not to be detected as dev")
	}
}

func makeTestTarGz(t *testing.T, binContent []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	hdr := &tar.Header{
		Name: "intra",
		Mode: 0o755,
		Size: int64(len(binContent)),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("WriteHeader: %v", err)
	}
	if _, err := tw.Write(binContent); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

func TestUpdaterCheckPassiveCacheAndApply(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho updated-v0.2.0\n")
	archive := makeTestTarGz(t, newBin)
	sum := sha256.Sum256(archive)
	validHash := hex.EncodeToString(sum[:])

	var releaseHits atomic.Int32
	var badChecksum atomic.Bool

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/emreakdik/42-cli/releases/latest":
			releaseHits.Add(1)
			_ = json.NewEncoder(w).Encode(Release{
				TagName: "v0.2.0",
				HTMLURL: "https://github.com/emreakdik/42-cli/releases/tag/v0.2.0",
				Assets: []ReleaseAsset{
					{Name: "42-cli_linux_amd64.tar.gz", BrowserDownloadURL: srv.URL + "/dl/42-cli_linux_amd64.tar.gz"},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/dl/checksums.txt"},
				},
			})
		case "/dl/42-cli_linux_amd64.tar.gz":
			_, _ = w.Write(archive)
		case "/dl/checksums.txt":
			h := validHash
			if badChecksum.Load() {
				h = strings.Repeat("0", 64)
			}
			fmt.Fprintf(w, "%s  42-cli_linux_amd64.tar.gz\n", h)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	targetBin := filepath.Join(tmpDir, "intra")
	if err := os.WriteFile(targetBin, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("write old binary: %v", err)
	}

	u := &Updater{
		APIBase:    srv.URL,
		Repo:       "emreakdik/42-cli",
		CacheDir:   cacheDir,
		HTTPClient: srv.Client(),
		GOOS:       "linux",
		GOARCH:     "amd64",
		Now:        func() time.Time { return time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC) },
	}

	// Dev version is never passively nagged.
	if res := u.CheckPassive(context.Background(), "dev"); res != nil {
		t.Fatalf("expected nil passive check for dev version, got %+v", res)
	}

	// First passive check hits GitHub once and caches result.
	res := u.CheckPassive(context.Background(), "v0.1.2")
	if res == nil || !res.UpdateAvail || res.LatestVersion != "v0.2.0" {
		t.Fatalf("expected v0.2.0 update available, got %+v", res)
	}
	// Second passive check reads from cache (still 1 HTTP hit).
	res2 := u.CheckPassive(context.Background(), "v0.1.2")
	if res2 == nil || releaseHits.Load() != 1 {
		t.Fatalf("expected cached passive check (hits=1), got hits=%d res=%+v", releaseHits.Load(), res2)
	}

	// Recording decline suppresses passive prompt within cooldown.
	u.RecordDeclined("v0.2.0")
	if resDeclined := u.CheckPassive(context.Background(), "v0.1.2"); resDeclined != nil {
		t.Fatalf("expected declined version to be suppressed, got %+v", resDeclined)
	}

	// Apply rejects tampered checksum.
	badChecksum.Store(true)
	if err := u.Apply(context.Background(), res.Release, targetBin); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	badChecksum.Store(false)

	// Apply with valid checksum atomically replaces target binary.
	if err := u.Apply(context.Background(), res.Release, targetBin); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	gotBin, err := os.ReadFile(targetBin)
	if err != nil {
		t.Fatalf("read replaced binary: %v", err)
	}
	if !bytes.Equal(gotBin, newBin) {
		t.Fatalf("replaced binary content mismatch: got %q", string(gotBin))
	}
}

func TestCheckPassiveWaitsAfterFailure(t *testing.T) {
	var hits atomic.Int32
	var up atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if !up.Load() {
			http.Error(w, "rate limited", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(Release{TagName: "v0.2.0"})
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 16, 20, 0, 0, 0, time.UTC)
	u := &Updater{APIBase: srv.URL, Repo: "emreakdik/42-cli", CacheDir: t.TempDir(), HTTPClient: srv.Client(), Now: func() time.Time { return now }}
	check := func() *CheckResult { return u.CheckPassive(context.Background(), "v0.1.2") }

	// A canceled command says nothing about GitHub.
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if u.CheckPassive(canceled, "v0.1.2"); u.LoadState() != nil {
		t.Error("a canceled check must not be recorded as a failure")
	}

	check()
	now = now.Add(59 * time.Minute)
	if check(); hits.Load() != 1 {
		t.Fatalf("expected no new check within an hour of a failure, got %d", hits.Load())
	}

	// An explicit 'intra update' ignores the wait and clears it.
	up.Store(true)
	if _, err := u.CheckLatest(context.Background(), "v0.1.2"); err != nil || !u.LoadState().FailedAt.IsZero() {
		t.Fatalf("explicit check: err=%v state=%+v", err, u.LoadState())
	}

	// A failure later on keeps what is known and is retried after the hour.
	now = now.Add(13 * time.Hour)
	up.Store(false)
	check()
	now = now.Add(61 * time.Minute)
	up.Store(true)
	before := hits.Load()
	if res := check(); res == nil || res.LatestVersion != "v0.2.0" || hits.Load() != before+1 {
		t.Errorf("expected a fresh check after an hour, got %+v hits=%d", res, hits.Load()-before)
	}
}
