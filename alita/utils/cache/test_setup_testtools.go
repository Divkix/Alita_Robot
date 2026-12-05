//go:build testtools

package cache

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	gocache "github.com/eko/gocache/lib/v4/cache"
	"github.com/eko/gocache/lib/v4/marshaler"
	"github.com/eko/gocache/lib/v4/store"
	"github.com/redis/go-redis/v9"
)

type cacheMemoryStore struct {
	mu   sync.RWMutex
	data map[string][]byte
	ttls map[string]time.Time
}

func newCacheMemoryStore() *cacheMemoryStore {
	return &cacheMemoryStore{
		data: make(map[string][]byte),
		ttls: make(map[string]time.Time),
	}
}

func (m *cacheMemoryStore) Get(_ context.Context, key any) (any, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	k := fmt.Sprint(key)
	if expiry, ok := m.ttls[k]; ok && time.Now().After(expiry) {
		return nil, fmt.Errorf("key expired")
	}
	v, ok := m.data[k]
	if !ok {
		return nil, fmt.Errorf("key not found")
	}
	return v, nil
}

func (m *cacheMemoryStore) GetWithTTL(_ context.Context, key any) (any, time.Duration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	k := fmt.Sprint(key)
	v, ok := m.data[k]
	if !ok {
		return nil, 0, fmt.Errorf("key not found")
	}
	if expiry, ok := m.ttls[k]; ok {
		ttl := time.Until(expiry)
		if ttl < 0 {
			return nil, 0, fmt.Errorf("key expired")
		}
		return v, ttl, nil
	}
	return v, 0, nil
}

func (m *cacheMemoryStore) Set(_ context.Context, key, value any, options ...store.Option) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	k := fmt.Sprint(key)
	switch v := value.(type) {
	case []byte:
		m.data[k] = v
	case string:
		m.data[k] = []byte(v)
	default:
		return fmt.Errorf("unsupported value type %T", value)
	}
	if expiration := store.ApplyOptions(options...).Expiration; expiration > 0 {
		m.ttls[k] = time.Now().Add(expiration)
	} else {
		delete(m.ttls, k)
	}
	return nil
}

func (m *cacheMemoryStore) Delete(_ context.Context, key any) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	k := fmt.Sprint(key)
	delete(m.data, k)
	delete(m.ttls, k)
	return nil
}

func (m *cacheMemoryStore) Invalidate(context.Context, ...store.InvalidateOption) error {
	return nil
}

func (m *cacheMemoryStore) Clear(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.data = make(map[string][]byte)
	m.ttls = make(map[string]time.Time)
	return nil
}

func (m *cacheMemoryStore) GetType() string {
	return "cache-memory-test"
}

// InitTestMarshal installs an in-memory cache marshaler for package test suites.
// The returned function restores the previous cache state.
func InitTestMarshal() func() {
	previousMarshal, previousManager, previousRedisClient := GetCacheState()

	manager := gocache.New[any](newCacheMemoryStore())
	SetCacheState(marshaler.New(manager), manager, nil)

	return func() {
		SetCacheState(previousMarshal, previousManager, previousRedisClient)
	}
}

// SetupTestMemoryMarshaler installs an in-memory cache marshaler for the duration of a test.
func SetupTestMemoryMarshaler(t *testing.T) {
	t.Helper()

	previousMarshal, previousManager, previousRedisClient := GetCacheState()

	manager := gocache.New[any](newCacheMemoryStore())
	SetCacheState(marshaler.New(manager), manager, nil)

	t.Cleanup(func() {
		SetCacheState(previousMarshal, previousManager, previousRedisClient)
	})
}

// SetRedisClientForTest replaces the package-level Redis client with the
// provided client and restores the original when the test finishes.
// Used by tests that need a real Redis client (e.g. backed by miniredis)
// without relying on a live Redis server.
func SetRedisClientForTest(t *testing.T, client *redis.Client) {
	t.Helper()
	prevMarshal, prevManager, previous := GetCacheState()
	SetCacheState(prevMarshal, prevManager, client)
	t.Cleanup(func() {
		curMarshal, curManager, _ := GetCacheState()
		SetCacheState(curMarshal, curManager, previous)
	})
}

// SetMarshal replaces the marshaler alone, leaving the manager and the Redis
// client as they are.
func SetMarshal(m *marshaler.Marshaler) {
	marshalMu.Lock()
	defer marshalMu.Unlock()
	marshal = m
}

// GetCacheState returns the marshaler, manager and Redis client together, for
// a test to restore them with SetCacheState.
func GetCacheState() (*marshaler.Marshaler, *gocache.Cache[any], *redis.Client) {
	marshalMu.RLock()
	defer marshalMu.RUnlock()
	return marshal, Manager, redisClient
}

// DisableRedisForTest drops the Redis client, leaving the marshaler, and
// returns a function restoring it.
func DisableRedisForTest() (restore func()) {
	marshalMu.Lock()
	previous := redisClient
	redisClient = nil
	marshalMu.Unlock()
	return func() {
		marshalMu.Lock()
		redisClient = previous
		marshalMu.Unlock()
	}
}
