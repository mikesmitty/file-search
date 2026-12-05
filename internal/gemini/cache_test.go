package gemini

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/genai"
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestIsResourceMissingError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"api 404", genai.APIError{Code: 404, Status: "NOT_FOUND", Message: "missing"}, true},
		{"api 403", genai.APIError{Code: 403, Status: "PERMISSION_DENIED", Message: "denied"}, true},
		{"wrapped api 404", fmt.Errorf("wrap: %w", genai.APIError{Code: 404}), true},
		{"ptr api 403", fmt.Errorf("wrap: %w", &genai.APIError{Status: "PERMISSION_DENIED"}), true},
		{"api 500", genai.APIError{Code: 500, Status: "INTERNAL", Message: "boom"}, false},
		{"string 404", errors.New("Error 404, Status: NOT_FOUND"), true},
		{"string 403", errors.New("Error 403, Status: PERMISSION_DENIED"), true},
		{"local file missing", os.ErrNotExist, false},
		{"other error", errors.New("connection refused"), false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isResourceMissingError(tc.err); got != tc.want {
				t.Errorf("isResourceMissingError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsLikelyModelError(t *testing.T) {
	tests := []struct {
		name      string
		modelName string
		storeName string
		err       error
		want      bool
	}{
		{
			name:      "deprecated model 404",
			modelName: "gemini-2.5-flash",
			storeName: "fileSearchStores/abc",
			err:       errors.New("Error 404, Message: This model models/gemini-2.5-flash is no longer available, Status: NOT_FOUND"),
			want:      true,
		},
		{
			name:      "store not found 404",
			modelName: "gemini-2.5-flash",
			storeName: "fileSearchStores/abc",
			err:       errors.New("Error 404, Message: FileSearchStore fileSearchStores/abc not found, Status: NOT_FOUND"),
			want:      false,
		},
		{
			name:      "store name containing word model",
			modelName: "gemini-2.5-flash",
			storeName: "fileSearchStores/my-model-store",
			err:       errors.New("Error 404, Message: fileSearchStores/my-model-store not found, Status: NOT_FOUND"),
			want:      false,
		},
		{
			name:      "generic entity not found",
			modelName: "gemini-2.5-flash",
			storeName: "fileSearchStores/abc",
			err:       errors.New("Error 404, Message: Requested entity was not found., Status: NOT_FOUND"),
			want:      false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isLikelyModelError(tc.modelName, tc.storeName, tc.err); got != tc.want {
				t.Errorf("isLikelyModelError = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestClientCache_InvalidatesOnNotFoundAndForbidden(t *testing.T) {
	ctx := context.Background()
	storeID := "fileSearchStores/stale-store"
	docID := storeID + "/documents/stale-doc"
	fileID := "files/stale-file"

	newTestClient := func(t *testing.T, rt roundTripFunc) *Client {
		t.Helper()
		client, err := NewClientWithCache(ctx, "test-key", &http.Client{Transport: rt}, CacheConfig{
			Enabled: true,
			Dir:     t.TempDir(),
			NameTTL: time.Hour,
			ListTTL: time.Minute,
		})
		if err != nil {
			t.Fatalf("NewClientWithCache: %v", err)
		}
		client.cache.set("list:stores", time.Minute, []*genai.FileSearchStore{{Name: storeID, DisplayName: "kb"}})
		client.cache.set("names:stores", time.Hour, map[string]string{"kb": storeID})
		client.cache.set("list:docs:"+storeID, time.Minute, []*genai.Document{{Name: docID, DisplayName: "doc"}})
		client.cache.set("names:docs:"+storeID, time.Hour, map[string]string{"doc": docID})
		client.cache.set("list:files", time.Minute, []*genai.File{{Name: fileID, DisplayName: "f"}})
		client.cache.set("names:files", time.Hour, map[string]string{"f": fileID})
		return client
	}

	hasCache := func(c *Client, key string, ttl time.Duration) bool {
		var raw any
		return c.cache.get(ctx, key, ttl, &raw)
	}

	t.Run("Query store 404 invalidates store cache", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND","message":"FileSearchStore fileSearchStores/stale-store not found"}}`), nil
		})
		if _, err := c.Query(ctx, "hello", storeID, "gemini-2.5-flash", ""); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:stores", time.Hour) || hasCache(c, "list:stores", time.Minute) {
			t.Errorf("expected store caches invalidated on store 404")
		}
		if hasCache(c, "names:docs:"+storeID, time.Hour) || hasCache(c, "list:docs:"+storeID, time.Minute) {
			t.Errorf("expected doc caches invalidated on store 404")
		}
	})

	t.Run("Query model 404 preserves store cache", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND","message":"models/gemini-2.5-flash is not found"}}`), nil
		})
		if _, err := c.Query(ctx, "hello", storeID, "gemini-2.5-flash", ""); err == nil {
			t.Fatal("expected error")
		}
		if !hasCache(c, "names:stores", time.Hour) || !hasCache(c, "list:stores", time.Minute) {
			t.Errorf("expected store caches preserved on model 404")
		}
	})

	t.Run("DeleteStore 404 invalidates store cache", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND","message":"not found"}}`), nil
		})
		if err := c.DeleteStore(ctx, storeID, false); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:stores", time.Hour) || hasCache(c, "list:stores", time.Minute) {
			t.Errorf("expected store caches invalidated on DeleteStore 404")
		}
	})

	t.Run("GetStore 403 invalidates store cache", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusForbidden, `{"error":{"code":403,"status":"PERMISSION_DENIED","message":"denied"}}`), nil
		})
		if _, err := c.GetStore(ctx, storeID); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:stores", time.Hour) || hasCache(c, "list:stores", time.Minute) {
			t.Errorf("expected store caches invalidated on GetStore 403")
		}
	})

	t.Run("ListDocuments 404 invalidates store cache", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND","message":"not found"}}`), nil
		})
		// Bypass list:docs cache to reach the API
		if _, err := c.ListDocuments(ContextWithCacheBypass(ctx), storeID); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:stores", time.Hour) || hasCache(c, "list:docs:"+storeID, time.Minute) {
			t.Errorf("expected store and doc caches invalidated on ListDocuments 404")
		}
	})

	t.Run("DeleteFile and GetFile 403 invalidate file cache", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusForbidden, `{"error":{"code":403,"status":"PERMISSION_DENIED","message":"expired"}}`), nil
		})
		if err := c.DeleteFile(ctx, fileID); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:files", time.Hour) || hasCache(c, "list:files", time.Minute) {
			t.Errorf("expected file caches invalidated on DeleteFile 403")
		}

		c2 := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusForbidden, `{"error":{"code":403,"status":"PERMISSION_DENIED","message":"expired"}}`), nil
		})
		if _, err := c2.GetFile(ctx, fileID); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c2, "names:files", time.Hour) || hasCache(c2, "list:files", time.Minute) {
			t.Errorf("expected file caches invalidated on GetFile 403")
		}
	})

	t.Run("DeleteDocument 404 invalidates doc and store caches", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND","message":"not found"}}`), nil
		})
		if err := c.DeleteDocument(ctx, docID, false); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:docs:"+storeID, time.Hour) || hasCache(c, "list:docs:"+storeID, time.Minute) || hasCache(c, "names:stores", time.Hour) {
			t.Errorf("expected doc and store caches invalidated on DeleteDocument 404")
		}
	})

	t.Run("ImportFile 403 invalidates both file and store caches", func(t *testing.T) {
		c := newTestClient(t, func(r *http.Request) (*http.Response, error) {
			return jsonResponse(http.StatusForbidden, `{"error":{"code":403,"status":"PERMISSION_DENIED","message":"denied"}}`), nil
		})
		if err := c.ImportFile(ctx, fileID, storeID, &ImportFileOptions{Quiet: true}); err == nil {
			t.Fatal("expected error")
		}
		if hasCache(c, "names:files", time.Hour) || hasCache(c, "names:stores", time.Hour) {
			t.Errorf("expected both file and store caches invalidated on ImportFile 403")
		}
	})
}

func TestClientCache_ResolveNameMissBypassesListCache(t *testing.T) {
	ctx := context.Background()
	apiCalls := 0
	client, err := NewClientWithCache(ctx, "test-key", &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			apiCalls++
			switch {
			case strings.Contains(r.URL.Path, "/documents"):
				return jsonResponse(http.StatusOK, `{"documents":[{"name":"fileSearchStores/old/documents/d1","displayName":"old-doc"},{"name":"fileSearchStores/old/documents/d2","displayName":"new-doc"}]}`), nil
			case strings.Contains(r.URL.Path, "/fileSearchStores"):
				return jsonResponse(http.StatusOK, `{"fileSearchStores":[{"name":"fileSearchStores/old","displayName":"old-store"},{"name":"fileSearchStores/new","displayName":"new-store"}]}`), nil
			case strings.Contains(r.URL.Path, "/files"):
				return jsonResponse(http.StatusOK, `{"files":[{"name":"files/f1","displayName":"old-file"},{"name":"files/f2","displayName":"new-file"}]}`), nil
			default:
				return jsonResponse(http.StatusNotFound, `{}`), nil
			}
		}),
	}, CacheConfig{
		Enabled: true,
		Dir:     t.TempDir(),
		NameTTL: time.Hour,
		ListTTL: time.Minute,
	})
	if err != nil {
		t.Fatalf("NewClientWithCache: %v", err)
	}

	// Pre-populate stale caches missing the externally created resources.
	client.cache.set("list:stores", time.Minute, []*genai.FileSearchStore{{Name: "fileSearchStores/old", DisplayName: "old-store"}})
	client.cache.set("names:stores", time.Hour, map[string]string{"old-store": "fileSearchStores/old"})
	client.cache.set("list:files", time.Minute, []*genai.File{{Name: "files/f1", DisplayName: "old-file"}})
	client.cache.set("names:files", time.Hour, map[string]string{"old-file": "files/f1"})
	client.cache.set("list:docs:fileSearchStores/old", time.Minute, []*genai.Document{{Name: "fileSearchStores/old/documents/d1", DisplayName: "old-doc"}})
	client.cache.set("names:docs:fileSearchStores/old", time.Hour, map[string]string{"old-doc": "fileSearchStores/old/documents/d1"})

	// Existing store hits names:stores with 0 API calls.
	if id, err := client.ResolveStoreName(ctx, "old-store"); err != nil || id != "fileSearchStores/old" {
		t.Fatalf("ResolveStoreName(old-store) = %q, %v", id, err)
	}
	if apiCalls != 0 {
		t.Fatalf("expected 0 API calls on warm cache hit, got %d", apiCalls)
	}

	// Externally created store misses names:stores and bypasses warm list:stores.
	if id, err := client.ResolveStoreName(ctx, "new-store"); err != nil || id != "fileSearchStores/new" {
		t.Fatalf("ResolveStoreName(new-store) = %q, %v", id, err)
	}
	if apiCalls != 1 {
		t.Fatalf("expected 1 API call on store name miss, got %d", apiCalls)
	}

	// Externally created file misses names:files and bypasses warm list:files.
	if id, err := client.ResolveFileName(ctx, "new-file"); err != nil || id != "files/f2" {
		t.Fatalf("ResolveFileName(new-file) = %q, %v", id, err)
	}
	if apiCalls != 2 {
		t.Fatalf("expected 2 API calls after file name miss, got %d", apiCalls)
	}

	// Externally created document misses names:docs and bypasses warm list:docs.
	if id, err := client.ResolveDocumentName(ctx, "old-store", "new-doc"); err != nil || id != "fileSearchStores/old/documents/d2" {
		t.Fatalf("ResolveDocumentName(new-doc) = %q, %v", id, err)
	}
	if apiCalls != 3 {
		t.Fatalf("expected 3 API calls after doc name miss, got %d", apiCalls)
	}
}
