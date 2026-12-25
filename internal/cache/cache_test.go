package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

type samplePayload struct {
	Login string `json:"login"`
	Level int    `json:"level"`
}

func TestFileCacheSetGetExpireClear(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	fc := NewFileCache(dir)

	current := time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)
	fc.now = func() time.Time { return current }

	var got samplePayload
	hit, err := fc.Get("me", &got)
	if err != nil {
		t.Fatalf("Get on missing key failed: %v", err)
	}
	if hit {
		t.Fatalf("expected cache miss on empty cache")
	}

	want := samplePayload{Login: "eakdik", Level: 7}
	if err := fc.Set("me", want, 2*time.Minute); err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	hit, err = fc.Get("me", &got)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if !hit || got != want {
		t.Fatalf("expected hit=%v want=%+v, got hit=%v val=%+v", true, want, hit, got)
	}

	// Advance past TTL -> expect miss.
	current = current.Add(3 * time.Minute)
	var expired samplePayload
	hit, err = fc.Get("me", &expired)
	if err != nil {
		t.Fatalf("Get expired failed: %v", err)
	}
	if hit {
		t.Fatalf("expected cache miss after TTL expiry")
	}

	// Set again and test Delete + Clear.
	if err := fc.Set("k1", want, time.Minute); err != nil {
		t.Fatalf("Set k1 failed: %v", err)
	}
	if err := fc.Set("k2", want, time.Minute); err != nil {
		t.Fatalf("Set k2 failed: %v", err)
	}
	if err := fc.Delete("k1"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if hit, _ := fc.Get("k1", &got); hit {
		t.Fatalf("expected miss after Delete")
	}
	if err := fc.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if hit, _ := fc.Get("k2", &got); hit {
		t.Fatalf("expected miss after Clear")
	}
}

func TestFileCacheCorruptEntrySelfHeals(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	fc := NewFileCache(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(fc.pathFor("broken"), []byte("{not-json"), 0o600); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}

	var got samplePayload
	hit, err := fc.Get("broken", &got)
	if err != nil {
		t.Fatalf("expected nil error on corrupt entry, got %v", err)
	}
	if hit {
		t.Fatalf("expected miss on corrupt entry")
	}
	if _, statErr := os.Stat(fc.pathFor("broken")); !os.IsNotExist(statErr) {
		t.Fatalf("expected corrupt file to be removed, stat err = %v", statErr)
	}
}

func TestFileCacheStaleReadsAndPrune(t *testing.T) {
	dir := t.TempDir()
	fc := NewFileCache(dir)
	current := time.Now()
	fc.now = func() time.Time { return current }

	want := samplePayload{Login: "eakdik", Level: 7}
	if err := fc.Set("k", want, time.Minute); err != nil {
		t.Fatal(err)
	}
	current = current.Add(time.Hour)

	var got samplePayload
	if hit, _ := fc.Get("k", &got); hit {
		t.Fatal("expired entry must miss on Get")
	}
	if _, hit, _ := fc.GetStale("k", &got, 2*time.Hour); !hit || got != want {
		t.Fatalf("expected stale hit, got hit=%v val=%+v", hit, got)
	}
	if _, hit, _ := fc.GetStale("k", &got, time.Minute); hit {
		t.Fatal("entry older than maxStale must miss")
	}

	// A later process drops long-abandoned entries but keeps unrelated state files.
	other := filepath.Join(dir, "update_check.json")
	if err := os.WriteFile(other, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := NewFileCache(dir)
	later.now = func() time.Time { return current.Add(40 * 24 * time.Hour) }
	if err := later.Set("new", want, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fc.pathFor("k")); !os.IsNotExist(err) {
		t.Errorf("abandoned entry should be pruned, stat err=%v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("unrelated file must survive pruning: %v", err)
	}
}
