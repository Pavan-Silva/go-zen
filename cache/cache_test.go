package cache

import "testing"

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
