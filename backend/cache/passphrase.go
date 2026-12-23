package cache

import (
	"context"
	"sync"
	"time"
)

type entry struct {
	passphrase string
	expiresAt  time.Time
}

type PassphraseCache struct {
	mu      sync.Mutex
	entries map[string]*entry
	ttl     time.Duration
}

func NewPassphraseCache(ctx context.Context, ttl time.Duration) *PassphraseCache {
	c := &PassphraseCache{
		entries: make(map[string]*entry),
		ttl:     ttl,
	}
	go c.evictLoop(ctx)
	return c
}

func (c *PassphraseCache) Set(fingerprint, passphrase string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[fingerprint] = &entry{
		passphrase: passphrase,
		expiresAt:  time.Now().Add(c.ttl),
	}
}

func (c *PassphraseCache) Get(fingerprint string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[fingerprint]
	if !ok {
		return ""
	}
	if time.Now().After(e.expiresAt) {
		delete(c.entries, fingerprint)
		return ""
	}
	return e.passphrase
}

func (c *PassphraseCache) Has(fingerprint string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[fingerprint]
	if !ok {
		return false
	}
	if time.Now().After(e.expiresAt) {
		delete(c.entries, fingerprint)
		return false
	}
	return true
}

func (c *PassphraseCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*entry)
}

func (c *PassphraseCache) evictLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.mu.Lock()
			now := time.Now()
			for fp, e := range c.entries {
				if now.After(e.expiresAt) {
					delete(c.entries, fp)
				}
			}
			c.mu.Unlock()
		}
	}
}
