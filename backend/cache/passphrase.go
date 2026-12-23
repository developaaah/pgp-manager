package cache

import (
	"context"
	"sync"
	"time"
)

const evictInterval = 30 * time.Second

type entry struct {
	passphrase string
	storedAt   time.Time
}

type PassphraseCache struct {
	mu      sync.Mutex
	entries map[string]entry
	ttl     time.Duration
}

// NewPassphraseCache caches nothing for a TTL of 0 and forever for a negative one.
func NewPassphraseCache(ctx context.Context, ttl time.Duration) *PassphraseCache {
	c := &PassphraseCache{
		entries: make(map[string]entry),
		ttl:     ttl,
	}
	go c.evictLoop(ctx)
	return c
}

// SetTTL also applies to the passphrases that are already cached.
func (c *PassphraseCache) SetTTL(ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ttl = ttl
	c.evictExpired()
}

func (c *PassphraseCache) Set(fingerprint, passphrase string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ttl == 0 {
		return
	}
	c.entries[fingerprint] = entry{passphrase: passphrase, storedAt: time.Now()}
}

func (c *PassphraseCache) Get(fingerprint string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.evictExpired()
	return c.entries[fingerprint].passphrase
}

func (c *PassphraseCache) Has(fingerprint string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.evictExpired()
	_, ok := c.entries[fingerprint]
	return ok
}

func (c *PassphraseCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

func (c *PassphraseCache) evictExpired() {
	if c.ttl < 0 {
		return
	}
	for fingerprint, e := range c.entries {
		if time.Since(e.storedAt) >= c.ttl {
			delete(c.entries, fingerprint)
		}
	}
}

func (c *PassphraseCache) evictLoop(ctx context.Context) {
	ticker := time.NewTicker(evictInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.mu.Lock()
			c.evictExpired()
			c.mu.Unlock()
		}
	}
}
