package cache

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestNewDefaults(t *testing.T) {
	responseCache := New()
	if responseCache == nil {
		t.Fatal("expected cache")
	}
	if responseCache.store == nil {
		t.Fatal("expected default store")
	}
	if responseCache.ttl != defaultTTL {
		t.Fatalf("expected default ttl %v, got %v", defaultTTL, responseCache.ttl)
	}
	if responseCache.key == nil {
		t.Fatal("expected default key func")
	}
}

func TestNewPanicsOnMultipleConfigs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	New(Config{}, Config{})
}

func TestDefaultKeyIncludesHost(t *testing.T) {
	ctxA := &zen.Ctx{Request: httptest.NewRequest(http.MethodGet, "http://a.example/items?x=1", nil)}
	ctxB := &zen.Ctx{Request: httptest.NewRequest(http.MethodGet, "http://b.example/items?x=1", nil)}
	keyA := DefaultKey(ctxA)
	keyB := DefaultKey(ctxB)
	if keyA == keyB {
		t.Fatalf("default keys for different hosts collide: %q", keyA)
	}
	if keyA != "GET a.example /items?x=1" {
		t.Fatalf("default key=%q", keyA)
	}
}
