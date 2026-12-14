package cli

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestRenderHalfBlockAvatarDimensionsAndANSI(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 6), G: uint8(y * 4), B: 180, A: 255})
		}
	}

	rendered := renderHalfBlockAvatar(img, 14, 7)
	lines := strings.Split(rendered, "\n")
	if len(lines) != 7 {
		t.Fatalf("expected 7 lines, got %d", len(lines))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w != 14 {
			t.Errorf("line %d visual width = %d, want 14", i+1, w)
		}
		if !strings.Contains(line, "\x1b[38;2;") || !strings.Contains(line, "▀") {
			t.Errorf("line %d missing truecolor half-block escapes", i+1)
		}
	}
}

func TestLoadUserAvatarCachesAndValidates(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/avatar.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(buf.Bytes())
		case "/bad.png":
			_, _ = w.Write([]byte("not an image"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	gotImg, err := loadUserAvatar(context.Background(), srv.Client(), "yuakdik", srv.URL+"/avatar.png", false)
	if err != nil {
		t.Fatalf("first loadUserAvatar failed: %v", err)
	}
	if gotImg.Bounds().Dx() != 16 {
		t.Errorf("unexpected decoded image width %d", gotImg.Bounds().Dx())
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}

	// Second call should read from disk cache with 0 HTTP hits.
	_, err = loadUserAvatar(context.Background(), srv.Client(), "yuakdik", srv.URL+"/avatar.png", false)
	if err != nil {
		t.Fatalf("cached loadUserAvatar failed: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected cached hit count to stay 1, got %d", hits.Load())
	}

	// Corrupt image should fail decode cleanly.
	if _, err := loadUserAvatar(context.Background(), srv.Client(), "baduser", srv.URL+"/bad.png", true); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
}

func TestSaveAndClearLocalAvatar(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	img := image.NewRGBA(image.Rect(0, 0, 20, 20))
	img.Set(2, 2, color.RGBA{R: 10, G: 200, B: 120, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	srcFile := filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(srcFile, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write src file: %v", err)
	}

	dest, err := saveLocalAvatar("yuakdik", srcFile)
	if err != nil {
		t.Fatalf("saveLocalAvatar failed: %v", err)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("expected saved avatar at %s: %v", dest, err)
	}

	loaded, err := loadUserAvatar(context.Background(), nil, "yuakdik", "", false)
	if err != nil {
		t.Fatalf("loadUserAvatar from saved local file failed: %v", err)
	}
	if loaded.Bounds().Dx() != 20 {
		t.Errorf("expected width 20, got %d", loaded.Bounds().Dx())
	}

	if err := clearLocalAvatar("yuakdik"); err != nil {
		t.Fatalf("clearLocalAvatar failed: %v", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("expected cached avatar removed, got err=%v", err)
	}
}
