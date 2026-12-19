package ai

import (
	"strings"
	"sync"
	"time"
)

// maxAnswerCacheEntries caps the cache so a long-running process cannot grow
// it without bound.
const maxAnswerCacheEntries = 500

// cacheEntry is one stored answer and the moment it stops being valid.
type cacheEntry struct {
	value   string
	expires time.Time
}

// answerCache is a small in-memory cache for validated, database-backed
// answers. It is keyed by the normalized question plus the plan terms resolved
// for it, and entries expire after ttl. now is injectable so tests control
// time.
type answerCache struct {
	mu      sync.Mutex
	entries map[string]cacheEntry
	ttl     time.Duration
	now     func() time.Time
}

func newAnswerCache(ttl time.Duration, now func() time.Time) *answerCache {
	return &answerCache{
		entries: make(map[string]cacheEntry),
		ttl:     ttl,
		now:     now,
	}
}

// Get returns the cached answer for key when it exists and has not expired.
func (c *answerCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if !c.now().Before(entry.expires) {
		delete(c.entries, key)
		return "", false
	}
	return entry.value, true
}

// Set stores value under key until it expires, evicting entries first when the
// cache is full.
func (c *answerCache) Set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.entries[key]; !exists && len(c.entries) >= maxAnswerCacheEntries {
		c.evictLocked()
	}
	c.entries[key] = cacheEntry{value: value, expires: c.now().Add(c.ttl)}
}

// evictLocked makes room for one entry: expired entries go first, and if none
// are expired the entry closest to expiry is dropped.
func (c *answerCache) evictLocked() {
	now := c.now()
	oldestKey := ""
	var oldest time.Time
	for key, entry := range c.entries {
		if !now.Before(entry.expires) {
			delete(c.entries, key)
			continue
		}
		if oldestKey == "" || entry.expires.Before(oldest) {
			oldestKey, oldest = key, entry.expires
		}
	}
	if len(c.entries) >= maxAnswerCacheEntries && oldestKey != "" {
		delete(c.entries, oldestKey)
	}
}

// answerCacheKey identifies a question by its normalized text and the terms
// the planner resolved for it, so the same search reuses one answer.
func answerCacheKey(message string, plan queryPlan) string {
	return normalizeCacheText(message) + "|" + normalizeCacheText(plan.searchText())
}

// normalizeCacheText lowercases and collapses whitespace so cosmetic
// differences between two asks do not split the cache.
func normalizeCacheText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}
