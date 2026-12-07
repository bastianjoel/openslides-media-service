package database

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct {
	mediafiles map[int]Mediafile
	getCount   map[int]int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		mediafiles: map[int]Mediafile{
			1: {Data: []byte("one"), Mimetype: "text/plain"},
			2: {Data: []byte("two"), Mimetype: "text/plain"},
			3: {Data: []byte("three"), Mimetype: "text/plain"},
		},
		getCount: map[int]int{},
	}
}

func (s *fakeStore) Get(_ context.Context, id int) (Mediafile, error) {
	s.getCount[id]++
	mediafile, ok := s.mediafiles[id]
	if !ok {
		return Mediafile{}, ErrNotFound
	}
	return mediafile, nil
}

func (s *fakeStore) Set(_ context.Context, id int, mimetype string, data []byte) error {
	s.mediafiles[id] = Mediafile{Data: data, Mimetype: mimetype}
	return nil
}

func (s *fakeStore) Delete(_ context.Context, id int) error {
	delete(s.mediafiles, id)
	return nil
}

func TestCacheGet(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	db := NewCachingDatabase(store, 2)

	mediafile, err := db.Get(ctx, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(mediafile.Data) != "one" {
		t.Errorf("expected data 'one', got %q", mediafile.Data)
	}

	// Second get must be served from the cache.
	if _, err := db.Get(ctx, 1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if store.getCount[1] != 1 {
		t.Errorf("expected 1 database call, got %d", store.getCount[1])
	}
}

func TestCacheEviction(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	db := NewCachingDatabase(store, 2)

	// Fill the cache with 1 and 2. Touch 1, so 2 is the oldest entry.
	if _, err := db.Get(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, 1); err != nil {
		t.Fatal(err)
	}

	// Adding 3 evicts 2.
	if _, err := db.Get(ctx, 3); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Get(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if store.getCount[1] != 1 {
		t.Errorf("expected 1 to be cached, got %d database calls", store.getCount[1])
	}

	if _, err := db.Get(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if store.getCount[2] != 2 {
		t.Errorf("expected 2 to be evicted, got %d database calls", store.getCount[2])
	}
}

func TestCacheDisabled(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	db := NewCachingDatabase(store, 0)

	for range 3 {
		if _, err := db.Get(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}

	if store.getCount[1] != 3 {
		t.Errorf("expected 3 database calls, got %d", store.getCount[1])
	}
}

func TestCacheNotFound(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	db := NewCachingDatabase(store, 2)

	_, err := db.Get(ctx, 99)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// A failed get must not be cached.
	if _, err := db.Get(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
	if store.getCount[99] != 2 {
		t.Errorf("expected 2 database calls, got %d", store.getCount[99])
	}
}

func TestCacheDeleteInvalidates(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	db := NewCachingDatabase(store, 2)

	// Fill the cache with id 1.
	if _, err := db.Get(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if err := db.Delete(ctx, 1); err != nil {
		t.Fatal(err)
	}

	// The deleted mediafile must not be served from the cache anymore.
	if _, err := db.Get(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}
	if store.getCount[1] != 2 {
		t.Errorf("expected 2 database calls, got %d", store.getCount[1])
	}
}
