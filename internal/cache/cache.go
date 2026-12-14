// Package cache provides a local file-backed TTL cache for 42 API responses.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Cache defines a minimal key-value cache for serialized API payloads.
type Cache interface {
	Get(key string, dst any) (bool, error)
	Set(key string, value any, ttl time.Duration) error
	Delete(key string) error
	Clear() error
}

type envelope struct {
	StoredAt   time.Time       `json:"stored_at"`
	TTLSeconds int64           `json:"ttl_seconds"`
	Data       json.RawMessage `json:"data"`
}

// FileCache stores JSON-encoded cached responses under a directory on disk.
type FileCache struct {
	dir string
	now func() time.Time
}

// NewFileCache creates a FileCache rooted at dir.
func NewFileCache(dir string) *FileCache {
	return &FileCache{
		dir: dir,
		now: time.Now,
	}
}

// Get loads a cached item into dst if present and unexpired.
// Missing, expired, or corrupt entries return (false, nil).
func (c *FileCache) Get(key string, dst any) (bool, error) {
	path := c.pathFor(key)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read cache entry: %w", err)
	}

	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		_ = os.Remove(path)
		return false, nil
	}

	if env.TTLSeconds > 0 {
		expiresAt := env.StoredAt.Add(time.Duration(env.TTLSeconds) * time.Second)
		if c.now().After(expiresAt) {
			_ = os.Remove(path)
			return false, nil
		}
	}

	if err := json.Unmarshal(env.Data, dst); err != nil {
		_ = os.Remove(path)
		return false, nil
	}
	return true, nil
}

// Set writes value to disk under key with the given ttl.
func (c *FileCache) Set(key string, value any, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return fmt.Errorf("create cache dir %s: %w", c.dir, err)
	}

	payload, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal cache value: %w", err)
	}

	env := envelope{
		StoredAt:   c.now().UTC(),
		TTLSeconds: int64(ttl.Seconds()),
		Data:       payload,
	}
	encoded, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal cache envelope: %w", err)
	}

	tmp, err := os.CreateTemp(c.dir, ".cache-*")
	if err != nil {
		return fmt.Errorf("create temp cache file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod cache file: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write cache file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close cache file: %w", err)
	}
	if err := os.Rename(tmpPath, c.pathFor(key)); err != nil {
		return fmt.Errorf("rename cache file: %w", err)
	}
	cleanup = false
	return nil
}

// Delete removes a single cached key if it exists.
func (c *FileCache) Delete(key string) error {
	if err := os.Remove(c.pathFor(key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete cache key: %w", err)
	}
	return nil
}

// Clear removes all cached files in the cache directory.
func (c *FileCache) Clear() error {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read cache dir: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(c.dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove cache entry %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func (c *FileCache) pathFor(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".json")
}
