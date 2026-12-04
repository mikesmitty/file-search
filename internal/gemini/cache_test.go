package gemini

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestResourceCache_L1L2AndModTimeCoherence(t *testing.T) {
	dir := t.TempDir()
	c1 := NewResourceCache("test-key", CacheConfig{
		Enabled: true,
		Dir:     dir,
		NameTTL: time.Hour,
		ListTTL: time.Minute,
	})
	c2 := NewResourceCache("test-key", CacheConfig{
		Enabled: true,
		Dir:     dir,
		NameTTL: time.Hour,
		ListTTL: time.Minute,
	})

	ctx := context.Background()
	want := map[string]string{"my-store": "fileSearchStores/123"}
	c1.set("names:stores", c1.nameTTL, want)

	// c2 (separate process/instance) should read from L2 file.
	var got map[string]string
	if !c2.get(ctx, "names:stores", c2.nameTTL, &got) {
		t.Fatalf("expected c2 cache hit from L2 disk")
	}
	if got["my-store"] != "fileSearchStores/123" {
		t.Errorf("got %v, want %v", got, want)
	}

	// c1 invalidates; c2's L1 must notice missing/changed file.
	c1.invalidate("names:stores")
	var after map[string]string
	if c2.get(ctx, "names:stores", c2.nameTTL, &after) {
		t.Errorf("expected cache miss in c2 after c1 invalidation")
	}

	// ContextWithCacheBypass skips read.
	c1.set("names:stores", c1.nameTTL, want)
	var bypassed map[string]string
	if c1.get(ContextWithCacheBypass(ctx), "names:stores", c1.nameTTL, &bypassed) {
		t.Errorf("expected cache miss when context bypasses cache")
	}
}

func TestResourceCache_ExpirationAndKeyIsolation(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()

	c1 := NewResourceCache("key-one", CacheConfig{
		Enabled: true,
		Dir:     dir,
		NameTTL: 10 * time.Second,
		ListTTL: 10 * time.Second,
	})
	c1.nowFunc = func() time.Time { return now }

	c2 := NewResourceCache("key-two", CacheConfig{
		Enabled: true,
		Dir:     dir,
		NameTTL: 10 * time.Second,
		ListTTL: 10 * time.Second,
	})
	c2.nowFunc = func() time.Time { return now }

	c1.set("list:stores", c1.listTTL, []string{"s1"})

	var isolated []string
	if c2.get(context.Background(), "list:stores", c2.listTTL, &isolated) {
		t.Errorf("expected API key isolation between key-one and key-two")
	}

	// Advance past TTL
	now = now.Add(11 * time.Second)
	var expired []string
	if c1.get(context.Background(), "list:stores", c1.listTTL, &expired) {
		t.Errorf("expected cache miss after TTL expiry")
	}
}

func TestResourceCache_InvalidatePrefix(t *testing.T) {
	dir := t.TempDir()
	c := NewResourceCache("key", CacheConfig{
		Enabled: true,
		Dir:     dir,
		NameTTL: time.Hour,
		ListTTL: time.Minute,
	})

	c.set("list:docs:fileSearchStores/abc", c.listTTL, []string{"d1"})
	c.set("list:docs:fileSearchStores/xyz", c.listTTL, []string{"d2"})
	c.set("list:stores", c.listTTL, []string{"s1"})

	c.invalidatePrefix("list:docs:")

	var out []string
	if c.get(context.Background(), "list:docs:fileSearchStores/abc", c.listTTL, &out) {
		t.Errorf("expected docs cache to be invalidated")
	}
	if !c.get(context.Background(), "list:stores", c.listTTL, &out) {
		t.Errorf("expected stores cache to remain intact")
	}
	if _, err := os.Stat(c.filePath("list:stores")); err != nil {
		t.Errorf("expected stores cache file to exist: %v", err)
	}
}

func TestExpandHomeDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no user home dir available")
	}
	if got := expandHomeDir("~/.gemini/cache/file-search"); got != home+"/.gemini/cache/file-search" {
		t.Errorf("expandHomeDir = %q, want %q", got, home+"/.gemini/cache/file-search")
	}
	if got := expandHomeDir("/tmp/custom"); got != "/tmp/custom" {
		t.Errorf("expandHomeDir absolute = %q, want /tmp/custom", got)
	}
}
