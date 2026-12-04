package gemini

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type cacheBypassKey struct{}

// ContextWithCacheBypass returns a context that skips cache reads (writes still refresh the cache).
func ContextWithCacheBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, cacheBypassKey{}, true)
}

func isCacheBypassed(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(cacheBypassKey{}).(bool)
	return v
}

// CacheConfig configures the two-tier (L1 in-memory + L2 file-backed) resource/name cache.
type CacheConfig struct {
	Enabled bool
	Dir     string
	NameTTL time.Duration
	ListTTL time.Duration
}

// DefaultCacheDir returns the default user cache directory for file-search.
func DefaultCacheDir() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		return filepath.Join(os.TempDir(), "file-search-cache")
	}
	return filepath.Join(base, "file-search")
}

func apiKeyNamespace(apiKey string) string {
	if apiKey == "" {
		return "default"
	}
	sum := sha256.Sum256([]byte(apiKey))
	return hex.EncodeToString(sum[:4])
}

type diskCacheEntry struct {
	ExpiresAt time.Time       `json:"expires_at"`
	Data      json.RawMessage `json:"data"`
}

type l1CacheEntry struct {
	payload     json.RawMessage
	expiresAt   time.Time
	fileModTime time.Time
}

// ResourceCache provides thread-safe L1 (in-memory) + L2 (atomic file-backed JSON) caching.
type ResourceCache struct {
	enabled   bool
	dir       string
	nameTTL   time.Duration
	listTTL   time.Duration
	mu        sync.RWMutex
	l1        map[string]l1CacheEntry
	nowFunc   func() time.Time
}

func expandHomeDir(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// NewResourceCache creates a ResourceCache scoped to apiKey.
func NewResourceCache(apiKey string, cfg CacheConfig) *ResourceCache {
	dir := expandHomeDir(strings.TrimSpace(cfg.Dir))
	if dir == "" {
		dir = DefaultCacheDir()
	}
	nameTTL := cfg.NameTTL
	if nameTTL == 0 {
		nameTTL = 1 * time.Hour
	}
	listTTL := cfg.ListTTL
	if listTTL == 0 {
		listTTL = 60 * time.Second
	}

	return &ResourceCache{
		enabled: cfg.Enabled,
		dir:     filepath.Join(dir, apiKeyNamespace(apiKey)),
		nameTTL: nameTTL,
		listTTL: listTTL,
		l1:      make(map[string]l1CacheEntry),
		nowFunc: time.Now,
	}
}

func sanitizeCacheKey(key string) string {
	r := strings.NewReplacer("/", "_", ":", "_", "\\", "_", " ", "_")
	return r.Replace(key) + ".json"
}

func (rc *ResourceCache) filePath(key string) string {
	return filepath.Join(rc.dir, sanitizeCacheKey(key))
}

func (rc *ResourceCache) get(ctx context.Context, key string, ttl time.Duration, dst any) bool {
	if rc == nil || !rc.enabled || ttl <= 0 || isCacheBypassed(ctx) {
		return false
	}

	path := rc.filePath(key)
	info, err := os.Stat(path)
	if err != nil {
		rc.mu.Lock()
		delete(rc.l1, key)
		rc.mu.Unlock()
		return false
	}

	now := rc.nowFunc()
	modTime := info.ModTime()

	// Check L1 if backing file mtime hasn't changed.
	rc.mu.RLock()
	entry, ok := rc.l1[key]
	rc.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) && entry.fileModTime.Equal(modTime) {
		if err := json.Unmarshal(entry.payload, dst); err == nil {
			return true
		}
	}

	// Fallback to L2 disk read.
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var disk diskCacheEntry
	if err := json.Unmarshal(raw, &disk); err != nil {
		return false
	}
	if !now.Before(disk.ExpiresAt) {
		_ = os.Remove(path)
		rc.mu.Lock()
		delete(rc.l1, key)
		rc.mu.Unlock()
		return false
	}
	if err := json.Unmarshal(disk.Data, dst); err != nil {
		return false
	}

	rc.mu.Lock()
	rc.l1[key] = l1CacheEntry{
		payload:     disk.Data,
		expiresAt:   disk.ExpiresAt,
		fileModTime: modTime,
	}
	rc.mu.Unlock()
	return true
}

func (rc *ResourceCache) set(key string, ttl time.Duration, val any) {
	if rc == nil || !rc.enabled || ttl <= 0 {
		return
	}

	data, err := json.Marshal(val)
	if err != nil {
		return
	}
	expiresAt := rc.nowFunc().Add(ttl)
	envelope, err := json.Marshal(diskCacheEntry{
		ExpiresAt: expiresAt,
		Data:      data,
	})
	if err != nil {
		return
	}

	if err := os.MkdirAll(rc.dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(rc.dir, ".tmp-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(envelope); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}

	path := rc.filePath(key)
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return
	}

	var modTime time.Time
	if info, err := os.Stat(path); err == nil {
		modTime = info.ModTime()
	}
	rc.mu.Lock()
	rc.l1[key] = l1CacheEntry{
		payload:     data,
		expiresAt:   expiresAt,
		fileModTime: modTime,
	}
	rc.mu.Unlock()
}

func (rc *ResourceCache) invalidate(keys ...string) {
	if rc == nil || !rc.enabled {
		return
	}
	rc.mu.Lock()
	for _, k := range keys {
		delete(rc.l1, k)
	}
	rc.mu.Unlock()
	for _, k := range keys {
		_ = os.Remove(rc.filePath(k))
	}
}

func (rc *ResourceCache) invalidatePrefix(prefix string) {
	if rc == nil || !rc.enabled {
		return
	}
	rc.mu.Lock()
	for k := range rc.l1 {
		if strings.HasPrefix(k, prefix) {
			delete(rc.l1, k)
		}
	}
	rc.mu.Unlock()

	sanitizedPrefix := strings.NewReplacer("/", "_", ":", "_", "\\", "_", " ", "_").Replace(prefix)
	entries, err := os.ReadDir(rc.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), sanitizedPrefix) {
			_ = os.Remove(filepath.Join(rc.dir, e.Name()))
		}
	}
}
