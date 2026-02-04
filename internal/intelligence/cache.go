package intelligence

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"
)

// ResponseCache caches Claude CLI responses with TTL
type ResponseCache struct {
	mu      sync.RWMutex
	entries map[string]*cacheEntry
	maxAge  time.Duration
}

type cacheEntry struct {
	response  string
	timestamp time.Time
	hits      int
}

// NewResponseCache creates a new response cache with the given TTL
func NewResponseCache(maxAge time.Duration) *ResponseCache {
	return &ResponseCache{
		entries: make(map[string]*cacheEntry),
		maxAge:  maxAge,
	}
}

// Get retrieves a cached response if it exists and is within TTL
func (c *ResponseCache) Get(prompt string) (string, bool) {
	hash := hashPrompt(prompt)

	c.mu.RLock()
	entry, ok := c.entries[hash]
	c.mu.RUnlock()

	if !ok {
		return "", false
	}

	if time.Since(entry.timestamp) > c.maxAge {
		// Expired
		c.mu.Lock()
		delete(c.entries, hash)
		c.mu.Unlock()
		return "", false
	}

	c.mu.Lock()
	entry.hits++
	c.mu.Unlock()

	return entry.response, true
}

// Set stores a response in the cache
func (c *ResponseCache) Set(prompt, response string) {
	hash := hashPrompt(prompt)

	c.mu.Lock()
	c.entries[hash] = &cacheEntry{
		response:  response,
		timestamp: time.Now(),
	}

	// Evict old entries if cache is too large
	if len(c.entries) > 100 {
		c.evictOldest()
	}
	c.mu.Unlock()
}

// evictOldest removes the oldest entry. Must be called with lock held.
func (c *ResponseCache) evictOldest() {
	var oldestKey string
	var oldestTime time.Time

	for key, entry := range c.entries {
		if oldestKey == "" || entry.timestamp.Before(oldestTime) {
			oldestKey = key
			oldestTime = entry.timestamp
		}
	}

	if oldestKey != "" {
		delete(c.entries, oldestKey)
	}
}

func hashPrompt(prompt string) string {
	h := sha256.Sum256([]byte(prompt))
	return fmt.Sprintf("%x", h[:16])
}
