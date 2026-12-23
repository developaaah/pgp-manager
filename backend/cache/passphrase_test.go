package cache

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestTTL(t *testing.T) {
	tests := []struct {
		name       string
		ttl        time.Duration
		age        time.Duration
		wantCached bool
	}{
		{name: "zero never caches", ttl: 0, age: 0, wantCached: false},
		{name: "negative caches until quit", ttl: -time.Minute, age: 1000 * time.Hour, wantCached: true},
		{name: "within the TTL", ttl: time.Hour, age: 59 * time.Minute, wantCached: true},
		{name: "after the TTL", ttl: time.Hour, age: time.Hour, wantCached: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cache := NewPassphraseCache(t.Context(), tt.ttl)
				cache.Set("key", "secret")
				time.Sleep(tt.age)

				if got := cache.Has("key"); got != tt.wantCached {
					t.Errorf("Has = %v, want %v", got, tt.wantCached)
				}
				if got := cache.Get("key") == "secret"; got != tt.wantCached {
					t.Errorf("Get returned the passphrase = %v, want %v", got, tt.wantCached)
				}
			})
		})
	}
}

func TestSetTTLAppliesToCachedPassphrases(t *testing.T) {
	cache := NewPassphraseCache(t.Context(), time.Hour)
	cache.Set("key", "secret")

	cache.SetTTL(0)

	if cache.Has("key") {
		t.Error("passphrase survives switching the cache off")
	}
}
