package mermaid

import (
	"container/list"
	"sync"
)

const (
	defaultCacheMaxEntries   = 64
	defaultCacheMaxBytes     = 4 << 20
	defaultLoggedHashesLimit = 256
)

type cacheKey struct {
	sourceHash [32]byte
	useASCII   bool
}

type cacheEntry struct {
	key      cacheKey
	unstyled string
	errKind  string
	err      error
}

// Cache is a bounded, thread-safe session cache for rendered Mermaid layouts
// and deterministic failure records.
type Cache struct {
	mu           sync.Mutex
	maxEntries   int
	maxBytes     int
	totalBytes   int
	entries      map[cacheKey]*list.Element
	order        *list.List
	loggedHashes map[[32]byte]struct{}
}

// NewCache creates a bounded session Cache with default capacity limits.
func NewCache() *Cache {
	return &Cache{
		maxEntries:   defaultCacheMaxEntries,
		maxBytes:     defaultCacheMaxBytes,
		entries:      make(map[cacheKey]*list.Element),
		order:        list.New(),
		loggedHashes: make(map[[32]byte]struct{}),
	}
}

func (c *Cache) get(key cacheKey) (cacheEntry, bool) {
	if c == nil {
		return cacheEntry{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.entries == nil {
		return cacheEntry{}, false
	}
	elem, ok := c.entries[key]
	if !ok {
		return cacheEntry{}, false
	}
	c.order.MoveToFront(elem)
	entry, ok := elem.Value.(cacheEntry)
	if !ok {
		return cacheEntry{}, false
	}
	return entry, true
}

func (c *Cache) put(entry cacheEntry) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.maxEntries <= 0 || len(entry.unstyled) > c.maxBytes {
		return
	}
	if c.entries == nil {
		c.entries = make(map[cacheKey]*list.Element)
	}
	if c.order == nil {
		c.order = list.New()
	}

	if elem, ok := c.entries[entry.key]; ok {
		if prev, valid := elem.Value.(cacheEntry); valid {
			c.totalBytes -= len(prev.unstyled)
		}
		elem.Value = entry
		c.totalBytes += len(entry.unstyled)
		c.order.MoveToFront(elem)
		for c.totalBytes > c.maxBytes {
			back := c.order.Back()
			if back == nil || back == elem {
				break
			}
			c.evictElement(back)
		}
		return
	}

	for len(c.entries) >= c.maxEntries || c.totalBytes+len(entry.unstyled) > c.maxBytes {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.evictElement(back)
	}

	elem := c.order.PushFront(entry)
	c.entries[entry.key] = elem
	c.totalBytes += len(entry.unstyled)
}

func (c *Cache) evictElement(elem *list.Element) {
	c.order.Remove(elem)
	if entry, ok := elem.Value.(cacheEntry); ok {
		delete(c.entries, entry.key)
		c.totalBytes -= len(entry.unstyled)
	}
}

func (c *Cache) markLogged(hash [32]byte) bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.loggedHashes == nil {
		c.loggedHashes = make(map[[32]byte]struct{})
	}
	if _, seen := c.loggedHashes[hash]; seen {
		return false
	}
	if len(c.loggedHashes) >= defaultLoggedHashesLimit {
		clear(c.loggedHashes)
	}
	c.loggedHashes[hash] = struct{}{}
	return true
}
