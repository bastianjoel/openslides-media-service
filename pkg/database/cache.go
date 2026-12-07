package database

import (
	"container/list"
	"context"
	"sync"
)

// CachingDatabase wraps a Store with a LRU cache.
type CachingDatabase struct {
	db       Store
	capacity int

	mutex sync.Mutex
	cache map[int]*list.Element
	lru   *list.List
}

type cacheEntry struct {
	id       int
	mimetype string
	data     []byte
}

// NewCachingDatabase creates a caching database with the given cache
// capacity. A capacity of 0 or less disables the cache.
func NewCachingDatabase(db Store, capacity int) *CachingDatabase {
	return &CachingDatabase{
		db:       db,
		capacity: capacity,
		cache:    map[int]*list.Element{},
		lru:      list.New(),
	}
}

// Close closes the database.
func (cdb *CachingDatabase) Close() {
	if closer, ok := cdb.db.(interface{ Close() }); ok {
		closer.Close()
	}
}

// Get returns the mediafile with the given id.
func (cdb *CachingDatabase) Get(ctx context.Context, id int) (Mediafile, error) {
	if cdb.capacity <= 0 {
		return cdb.db.Get(ctx, id)
	}

	cdb.mutex.Lock()
	defer cdb.mutex.Unlock()

	if element, ok := cdb.cache[id]; ok {
		cdb.lru.MoveToFront(element)
		entry := element.Value.(*cacheEntry)
		return Mediafile{Data: entry.data, Mimetype: entry.mimetype}, nil
	}

	mediafile, err := cdb.db.Get(ctx, id)
	if err != nil {
		return Mediafile{}, err
	}

	entry := &cacheEntry{id: id, mimetype: mediafile.Mimetype, data: mediafile.Data}
	element := cdb.lru.PushFront(entry)
	cdb.cache[id] = element

	if cdb.lru.Len() > cdb.capacity {
		oldest := cdb.lru.Back()
		if oldest != nil {
			cdb.lru.Remove(oldest)
			delete(cdb.cache, oldest.Value.(*cacheEntry).id)
		}
	}

	return mediafile, nil
}

// Set adds a new mediafile.
func (cdb *CachingDatabase) Set(ctx context.Context, id int, mimetype string, data []byte) error {
	return cdb.db.Set(ctx, id, mimetype, data)
}

// Delete removes a mediafile and invalidates the cache entry.
func (cdb *CachingDatabase) Delete(ctx context.Context, id int) error {
	// Invalidate before and after the database call, so a concurrent Get can
	// not re-cache the mediafile in between.
	cdb.invalidate(id)
	if err := cdb.db.Delete(ctx, id); err != nil {
		return err
	}
	cdb.invalidate(id)
	return nil
}

func (cdb *CachingDatabase) invalidate(id int) {
	if cdb.capacity <= 0 {
		return
	}

	cdb.mutex.Lock()
	defer cdb.mutex.Unlock()

	if element, ok := cdb.cache[id]; ok {
		cdb.lru.Remove(element)
		delete(cdb.cache, id)
	}
}
