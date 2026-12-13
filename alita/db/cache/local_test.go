//go:build testtools

package cache

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	gocache "github.com/eko/gocache/lib/v4/cache"
	"github.com/eko/gocache/lib/v4/marshaler"
	"github.com/eko/gocache/lib/v4/store"
	gocache_store "github.com/eko/gocache/store/redis/v4"
	"github.com/redis/go-redis/v9"

	"github.com/divkix/Alita_Robot/alita/config"
	utilsCache "github.com/divkix/Alita_Robot/alita/utils/cache"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
)

// setupLocalRedis wires the real gocache -> Redis -> msgpack stack against
// miniredis with the local layer set to ttlSeconds (0 disables it).
func setupLocalRedis(t *testing.T, ttlSeconds int) *miniredis.Miniredis {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	manager := gocache.New[any](gocache_store.NewRedis(client))
	previousMarshal, previousManager, previousClient := utilsCache.GetCacheState()
	utilsCache.SetCacheState(marshaler.New(manager), manager, client)

	previousConfig := config.AppConfig
	cfg := config.Config{}
	if previousConfig != nil {
		cfg = *previousConfig
	}
	cfg.DisableCache = false
	cfg.CacheLocalTTLSeconds = ttlSeconds
	cfg.CacheLocalMaxEntries = 1000
	config.AppConfig = &cfg
	resetLocalForTest()

	t.Cleanup(func() {
		beforeLocalSetHook = nil
		config.AppConfig = previousConfig
		resetLocalForTest()
		_ = client.Close()
		utilsCache.SetCacheState(previousMarshal, previousManager, previousClient)
	})
	return mr
}

// countingLoader returns value and counts how often the database would be hit.
func countingLoader[T any](calls *atomic.Int32, value T) func(context.Context) (T, error) {
	return func(context.Context) (T, error) {
		calls.Add(1)
		return value, nil
	}
}

func TestLocalHitAvoidsRedis(t *testing.T) {
	mr := setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_hit", int64(1))
	var calls atomic.Int32

	if got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "v1")); err != nil || got != "v1" {
		t.Fatalf("first load = %q, %v; want v1, nil", got, err)
	}
	mr.FlushAll()
	mr.Close()

	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "from-db"))
	if err != nil || got != "v1" {
		t.Fatalf("second read = %q, %v; want v1 from the local layer", got, err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls = %d, want 1", n)
	}
}

func TestLocalPopulatedFromRedisHit(t *testing.T) {
	mr := setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_redis_hit", int64(1))
	if err := utilsCache.GetMarshal().Set(ctx, key, "from-redis", store.WithExpiration(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32

	if got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "from-db")); err != nil || got != "from-redis" {
		t.Fatalf("first read = %q, %v; want from-redis", got, err)
	}
	mr.FlushAll()
	if got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "from-db")); err != nil || got != "from-redis" {
		t.Fatalf("second read = %q, %v; want from-redis from the local layer", got, err)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("loader calls = %d, want 0", n)
	}
}

func TestDeleteCacheEvictsLocal(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_delete", int64(1))
	var calls atomic.Int32

	if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "old")); err != nil {
		t.Fatal(err)
	}
	DeleteCache(key)
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "new"))
	if err != nil || got != "new" {
		t.Fatalf("read after DeleteCache = %q, %v; want new", got, err)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("loader calls = %d, want 2", n)
	}
}

// A DeleteCache that lands between the Redis read and the local population
// must win: the value read before the delete must not reach the local layer.
func TestDeleteDuringRedisHitDoesNotPopulateLocal(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_race_read", int64(1))
	if err := utilsCache.GetMarshal().Set(ctx, key, "stale", store.WithExpiration(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var fired atomic.Bool
	beforeLocalSetHook = func(k string) {
		if k == key && fired.CompareAndSwap(false, true) {
			DeleteCache(key)
		}
	}

	if got, err := GetFromCacheOrLoad(ctx, key, time.Minute, func(context.Context) (string, error) {
		t.Fatal("loader must not run on a Redis hit")
		return "", nil
	}); err != nil || got != "stale" {
		t.Fatalf("racing read = %q, %v; want stale (read before the delete)", got, err)
	}
	if !fired.Load() {
		t.Fatal("test hook did not run; the race was not staged")
	}

	var calls atomic.Int32
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "fresh"))
	if err != nil || got != "fresh" {
		t.Fatalf("read after racing delete = %q, %v; want fresh (stale copy survived locally)", got, err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls = %d, want 1", n)
	}
}

// Same race on the load path: a DeleteCache between the Redis SET and the
// local population must keep the loaded value out of the local layer.
func TestDeleteDuringLoadDoesNotPopulateLocal(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_race_load", int64(1))
	var fired atomic.Bool
	beforeLocalSetHook = func(k string) {
		if k == key && fired.CompareAndSwap(false, true) {
			DeleteCache(key)
		}
	}
	var calls atomic.Int32

	if got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "stale")); err != nil || got != "stale" {
		t.Fatalf("racing load = %q, %v; want stale", got, err)
	}
	if !fired.Load() {
		t.Fatal("test hook did not run; the race was not staged")
	}
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "fresh"))
	if err != nil || got != "fresh" {
		t.Fatalf("read after racing delete = %q, %v; want fresh (stale copy survived locally)", got, err)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("loader calls = %d, want 2", n)
	}
}

// redisHook runs before ahead of every Redis command and fails the command
// with the error before returns.
type redisHook struct{ before func(cmd redis.Cmder) error }

func (h redisHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (h redisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if err := h.before(cmd); err != nil {
			cmd.SetErr(err)
			return err
		}
		return next(ctx, cmd)
	}
}

func (h redisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}

// A read between DeleteCache's generation bump and its Redis DEL still finds
// the old value in Redis. That value must not stay in the local layer, where
// reads after DeleteCache returned would get it for CACHE_LOCAL_TTL.
func TestReadBeforeRedisDeleteKeepsNoLocalCopy(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_race_del", int64(1))
	var calls atomic.Int32
	if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "old")); err != nil {
		t.Fatal(err)
	}
	_, _, client := utilsCache.GetCacheState()
	var fired atomic.Bool
	client.AddHook(redisHook{before: func(cmd redis.Cmder) error {
		if cmd.Name() == "del" && fired.CompareAndSwap(false, true) {
			got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "unexpected"))
			if err != nil || got != "old" {
				t.Errorf("read before the Redis DEL = %q, %v; want old", got, err)
			}
		}
		return nil
	}})

	DeleteCache(key)
	if !fired.Load() {
		t.Fatal("test hook did not run; the race was not staged")
	}
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "new"))
	if err != nil || got != "new" {
		t.Fatalf("read after DeleteCache = %q, %v; want new", got, err)
	}
}

// A DeleteCache that cannot reach Redis leaves the old value there. Once
// Redis answers again, a read on this replica must not return it, and the
// retry job deletes it for the replicas that never saw the write.
func TestDeleteThatMissedRedisIsRetried(t *testing.T) {
	mr := setupLocalRedis(t, 10)
	ctx := context.Background()
	read := CacheKey("local_test_missed_del", int64(1))
	retried := CacheKey("local_test_missed_del", int64(2))
	var calls atomic.Int32
	for _, key := range []string{read, retried} {
		if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "old")); err != nil {
			t.Fatal(err)
		}
	}
	_, _, client := utilsCache.GetCacheState()
	var down atomic.Bool
	client.AddHook(redisHook{before: func(redis.Cmder) error {
		if down.Load() {
			return errors.New("redis is down")
		}
		return nil
	}})

	down.Store(true)
	DeleteCache(read)
	DeleteCache(retried)
	down.Store(false)

	got, err := GetFromCacheOrLoad(ctx, read, time.Minute, countingLoader(&calls, "new"))
	if err != nil || got != "new" {
		t.Fatalf("read after Redis recovered = %q, %v; want new", got, err)
	}
	if !jobs.Registered(pendingDeletesJob) {
		t.Fatalf("job %q is not registered", pendingDeletesJob)
	}
	if err := retryPendingDeletes(ctx); err != nil {
		t.Fatal(err)
	}
	if mr.Exists(retried) {
		t.Fatalf("Redis still holds %s after the retry job ran", retried)
	}
}

func TestLocalEntryExpiresAfterTTL(t *testing.T) {
	setupLocalRedis(t, 1)
	// The LRU times entries with the wall clock and CACHE_LOCAL_TTL has whole
	// seconds; a sub-second layer keeps the wait short.
	useShortLocalTTLForTest(utilsCache.GetMarshal())
	ctx := context.Background()
	var (
		key   string
		calls atomic.Int32
		start time.Time
		got   string
	)

	// A within-TTL read proves nothing if staging outlived the TTL, so a slow
	// attempt retries on a fresh key; skipping would fail the make test gate.
	for attempt := int64(1); ; attempt++ {
		key = CacheKey("local_test_ttl", attempt)
		calls.Store(0)
		start = time.Now()
		if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "v1")); err != nil {
			t.Fatal(err)
		}
		// Another replica updates Redis without touching this replica's memory.
		if err := utilsCache.GetMarshal().Set(ctx, key, "v2", store.WithExpiration(time.Minute)); err != nil {
			t.Fatal(err)
		}
		got, _ = GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "db"))
		if time.Since(start) < shortLocalTTL {
			break
		}
		if attempt == 5 {
			t.Fatalf("staging outlived the %v local TTL on %d attempts", shortLocalTTL, attempt)
		}
	}
	if got != "v1" {
		t.Fatalf("read within TTL = %q, want v1 from the local layer", got)
	}
	// The entry was stored after start, so it cannot lapse before start+TTL.
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ = GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "db"))
		if got == "v2" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("read after TTL = %q, want v2 from Redis", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if elapsed := time.Since(start); elapsed < shortLocalTTL {
		t.Fatalf("local entry expired after %v, before its %v TTL", elapsed, shortLocalTTL)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls = %d, want 1", n)
	}
}

func TestLocalHitsReturnIndependentCopies(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_copy", int64(1))
	var calls atomic.Int32

	if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, []string{"a", "b"})); err != nil {
		t.Fatal(err)
	}
	first, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, []string{"db"}))
	if err != nil {
		t.Fatal(err)
	}
	first[0] = "mutated"
	second, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, []string{"db"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 2 || second[0] != "a" || second[1] != "b" {
		t.Fatalf("second read = %v, want [a b]; a caller's mutation leaked into the cache", second)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls = %d, want 1", n)
	}
}

func TestLocalLayerDisabledWithZeroTTL(t *testing.T) {
	mr := setupLocalRedis(t, 0)
	ctx := context.Background()
	key := CacheKey("local_test_disabled", int64(1))
	var calls atomic.Int32

	if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "v1")); err != nil {
		t.Fatal(err)
	}
	if !mr.Exists(key) {
		t.Fatal("value was not written to Redis")
	}
	mr.FlushAll()
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "v2"))
	if err != nil || got != "v2" {
		t.Fatalf("read with layer off = %q, %v; want v2 from the loader", got, err)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("loader calls = %d, want 2", n)
	}
}

func TestSwappingBackingStoreDropsLocalEntries(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_swap", int64(1))
	var calls atomic.Int32

	if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "old-store")); err != nil {
		t.Fatal(err)
	}
	utilsCache.SetupTestMemoryMarshaler(t)
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, "new-store"))
	if err != nil || got != "new-store" {
		t.Fatalf("read after store swap = %q, %v; want new-store", got, err)
	}
}

// The load path hands Redis pre-encoded bytes; another replica (or this one
// after its local copy is gone) must decode them to the same value.
func TestLoadedValueRoundTripsThroughRedis(t *testing.T) {
	setupLocalRedis(t, 10)
	ctx := context.Background()
	key := CacheKey("local_test_roundtrip", int64(1))
	type settings struct {
		ChatID int64
		Words  []string
		On     bool
	}
	want := settings{ChatID: -1001, Words: []string{"a", "b"}, On: true}
	var calls atomic.Int32

	if _, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, want)); err != nil {
		t.Fatal(err)
	}
	var fromRedis settings
	if _, err := utilsCache.GetMarshal().Get(ctx, key, &fromRedis); err != nil {
		t.Fatalf("Redis read error = %v", err)
	}
	if fromRedis.ChatID != want.ChatID || !fromRedis.On || len(fromRedis.Words) != 2 || fromRedis.Words[1] != "b" {
		t.Fatalf("Redis value = %+v, want %+v", fromRedis, want)
	}
	resetLocalForTest()
	got, err := GetFromCacheOrLoad(ctx, key, time.Minute, countingLoader(&calls, settings{}))
	if err != nil || got.ChatID != want.ChatID || len(got.Words) != 2 {
		t.Fatalf("read after local reset = %+v, %v; want %+v", got, err, want)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("loader calls = %d, want 1", n)
	}
}
