package cli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDownloadPDFAndRunNorm(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/en.norm.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.7\n%mock-norm-content\n"))
		case "/bad.norm.pdf":
			_, _ = w.Write([]byte("<html>not a pdf</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var out bytes.Buffer
	err := runNorm(context.Background(), &rootOptions{}, srv.URL+"/%s.norm.pdf", "en", "", true, false, &out)
	if err != nil {
		t.Fatalf("first runNorm failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP download, got %d", hits.Load())
	}

	// Second call should reuse cached file without HTTP call.
	out.Reset()
	err = runNorm(context.Background(), &rootOptions{}, srv.URL+"/%s.norm.pdf", "en", "", true, false, &out)
	if err != nil {
		t.Fatalf("cached runNorm failed: %v", err)
	}
	if hits.Load() != 1 || !strings.Contains(out.String(), "Using cached") {
		t.Fatalf("expected cache reuse, hits=%d out=%q", hits.Load(), out.String())
	}

	// Reject non-PDF response.
	badDest := filepath.Join(t.TempDir(), "out.pdf")
	if err := downloadPDF(context.Background(), srv.Client(), srv.URL+"/bad.norm.pdf", badDest, 0o600); err == nil {
		t.Fatal("expected error on non-PDF content")
	}
	if _, statErr := os.Stat(badDest); !os.IsNotExist(statErr) {
		t.Fatalf("expected invalid PDF not to be saved")
	}

	// Reject invalid language code.
	if err := runNorm(context.Background(), &rootOptions{}, srv.URL+"/%s.norm.pdf", "../etc", "", true, false, &out); err == nil {
		t.Fatal("expected error on invalid language code")
	}
}
