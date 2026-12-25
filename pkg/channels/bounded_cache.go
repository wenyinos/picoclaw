package channels

import (
	"container/list"
	"sync"
	"time"
)

type boundedCacheEntry[K comparable, V any] struct {
	key       K
	value     V
	expiresAt time.Time
}

// BoundedCache is a concurrency-safe generic O(1) LRU cache with optional TTL.
// The front of order is the LRU entry and the back is the MRU entry. When ttl
// is enabled, operations that move an entry to the back also refresh expiresAt
// so expiration stays aligned with list order for amortized PurgeExpired scans.
type BoundedCache[K comparable, V any] struct {
	mu      sync.Mutex
	maxSize int
	ttl     time.Duration
	now     func() time.Time
	items   map[K]*list.Element
	order   *list.List
}

// NewBoundedCache creates a BoundedCache. A maxSize <= 0 leaves capacity
// unbounded; a ttl <= 0 disables expiration.
func NewBoundedCache[K comparable, V any](maxSize int, ttl time.Duration) *BoundedCache[K, V] {
	if maxSize < 0 {
		maxSize = 0
	}
	if ttl < 0 {
		ttl = 0
	}
	return &BoundedCache[K, V]{
		maxSize: maxSize,
		ttl:     ttl,
		now:     time.Now,
		items:   make(map[K]*list.Element),
		order:   list.New(),
	}
}

// Put inserts or updates key, moves it to MRU, and refreshes its TTL if enabled.
func (c *BoundedCache[K, V]) Put(key K, val V) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.nowTimeLocked()
	c.purgeExpiredLocked(now)

	if elem, ok := c.items[key]; ok {
		entry := elem.Value.(*boundedCacheEntry[K, V])
		entry.value = val
		entry.expiresAt = c.nextExpiryLocked(now)
		c.order.MoveToBack(elem)
		return
	}
	c.insertNewLocked(key, val, now)
}

// Get returns the value for key if present and unexpired, moving it to MRU and
// refreshing its TTL when enabled.
func (c *BoundedCache[K, V]) Get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[key]
	if !ok {
		return zero, false
	}
	now := c.nowTimeLocked()
	entry := elem.Value.(*boundedCacheEntry[K, V])
	if c.isExpiredLocked(entry, now) {
		c.removeElementLocked(elem)
		return zero, false
	}
	entry.expiresAt = c.nextExpiryLocked(now)
	c.order.MoveToBack(elem)
	return entry.value, true
}

// Peek returns the value for key if present and unexpired without altering LRU
// order or refreshing its TTL.
func (c *BoundedCache[K, V]) Peek(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[key]
	if !ok {
		return zero, false
	}
	entry := elem.Value.(*boundedCacheEntry[K, V])
	if c.isExpiredLocked(entry, c.nowTimeLocked()) {
		c.removeElementLocked(elem)
		return zero, false
	}
	return entry.value, true
}

// Delete removes key from the cache if present.
func (c *BoundedCache[K, V]) Delete(key K) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		c.removeElementLocked(elem)
	}
}

// AddIfAbsent inserts key with val and returns true if key is absent or expired.
func (c *BoundedCache[K, V]) AddIfAbsent(key K, val V) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.nowTimeLocked()
	c.purgeExpiredLocked(now)

	if elem, ok := c.items[key]; ok {
		entry := elem.Value.(*boundedCacheEntry[K, V])
		if !c.isExpiredLocked(entry, now) {
			return false
		}
		c.removeElementLocked(elem)
	}
	c.insertNewLocked(key, val, now)
	return true
}

// Mutate atomically updates or deletes key using fn. When keep is false, key is
// removed. When refreshOrder is true on a kept entry, it moves to MRU and
// refreshes its TTL.
func (c *BoundedCache[K, V]) Mutate(
	key K,
	refreshOrder bool,
	fn func(old V, exists bool) (next V, keep bool),
) {
	if c == nil || fn == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.nowTimeLocked()
	var (
		old    V
		exists bool
		elem   *list.Element
	)
	if existing, ok := c.items[key]; ok {
		entry := existing.Value.(*boundedCacheEntry[K, V])
		if c.isExpiredLocked(entry, now) {
			c.removeElementLocked(existing)
		} else {
			elem = existing
			old = entry.value
			exists = true
		}
	}

	next, keep := fn(old, exists)
	if !keep {
		if elem != nil {
			c.removeElementLocked(elem)
		}
		return
	}
	if elem != nil {
		entry := elem.Value.(*boundedCacheEntry[K, V])
		entry.value = next
		if refreshOrder {
			entry.expiresAt = c.nextExpiryLocked(now)
			c.order.MoveToBack(elem)
		}
		return
	}
	c.purgeExpiredLocked(now)
	c.insertNewLocked(key, next, now)
}

// PurgeExpired removes expired entries from the LRU head, stopping at the first
// unexpired entry.
func (c *BoundedCache[K, V]) PurgeExpired() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.purgeExpiredLocked(c.nowTimeLocked())
}

// Len returns the current number of stored entries (including not-yet-purged
// expired entries).
func (c *BoundedCache[K, V]) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

func (c *BoundedCache[K, V]) nowTimeLocked() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *BoundedCache[K, V]) nextExpiryLocked(now time.Time) time.Time {
	if c.ttl <= 0 {
		return time.Time{}
	}
	return now.Add(c.ttl)
}

func (c *BoundedCache[K, V]) isExpiredLocked(entry *boundedCacheEntry[K, V], now time.Time) bool {
	if c.ttl <= 0 || entry.expiresAt.IsZero() {
		return false
	}
	return !entry.expiresAt.After(now)
}

func (c *BoundedCache[K, V]) purgeExpiredLocked(now time.Time) int {
	if c.ttl <= 0 {
		return 0
	}
	removed := 0
	for {
		front := c.order.Front()
		if front == nil {
			break
		}
		entry := front.Value.(*boundedCacheEntry[K, V])
		if !c.isExpiredLocked(entry, now) {
			break
		}
		c.removeElementLocked(front)
		removed++
	}
	return removed
}

func (c *BoundedCache[K, V]) insertNewLocked(key K, val V, now time.Time) {
	if c.maxSize > 0 {
		for c.order.Len() >= c.maxSize {
			front := c.order.Front()
			if front == nil {
				break
			}
			c.removeElementLocked(front)
		}
	}
	elem := c.order.PushBack(&boundedCacheEntry[K, V]{
		key:       key,
		value:     val,
		expiresAt: c.nextExpiryLocked(now),
	})
	c.items[key] = elem
}

func (c *BoundedCache[K, V]) removeElementLocked(elem *list.Element) {
	entry := elem.Value.(*boundedCacheEntry[K, V])
	delete(c.items, entry.key)
	c.order.Remove(elem)
}
