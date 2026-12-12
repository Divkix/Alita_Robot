package tearbridge

import (
	"context"
	"time"

	"github.com/divkix/Alita_Robot/alita/db"
	dbcache "github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
)

// The cache model drives the read-through cache with a one-table repository
// written the way the alita/db packages write theirs: the write commits the
// row, then calls DeleteCache; the read goes through GetFromCacheOrLoad.

type kvArgs struct {
	NS    string   `json:"ns"`
	Key   string   `json:"key"`
	Value string   `json:"value"`
	Hold  string   `json:"hold"` // a Redis command to stop at: "del", "set" or ""
	Keys  []string `json:"keys"`
	Bug   string   `json:"bug"` // the model's planted bug, if any
}

func kvCacheKey(ns, key string) string { return dbcache.CacheKey("tear_kv", ns, key) }

func kvLoad(ctx context.Context, ns, key string) (string, error) {
	var values []string
	err := db.DB.WithContext(ctx).Raw(`SELECT v FROM tear_kv WHERE ns = ? AND k = ?`, ns, key).Scan(&values).Error
	if err != nil || len(values) == 0 {
		return "", err
	}
	return values[0], nil
}

func kvRead(ctx context.Context, ns, key string) (string, error) {
	return dbcache.GetFromCacheOrLoad(ctx, kvCacheKey(ns, key), time.Hour, func(ctx context.Context) (string, error) {
		return kvLoad(ctx, ns, key)
	})
}

func kvWrite(ctx context.Context, ns, key, value, bug string) error {
	err := db.DB.WithContext(ctx).Exec(`INSERT INTO tear_kv (ns, k, v) VALUES (?, ?, ?)
		ON CONFLICT (ns, k) DO UPDATE SET v = EXCLUDED.v`, ns, key, value).Error
	if err != nil {
		return err
	}
	if bug != "write-skips-invalidate" {
		dbcache.DeleteCache(kvCacheKey(ns, key))
	}
	return nil
}

// kvRedis is what Redis holds for key, bypassing the in-process layer, or nil.
func kvRedis(ctx context.Context, ns, key string) any {
	var v string
	if _, err := cache.GetMarshal().Get(ctx, kvCacheKey(ns, key), &v); err != nil {
		return nil
	}
	return v
}

func init() {
	setups = append(setups, func(ctx context.Context) error {
		return db.DB.WithContext(ctx).Exec(`CREATE TABLE IF NOT EXISTS tear_kv (
			ns text NOT NULL, k text NOT NULL, v text NOT NULL, PRIMARY KEY (ns, k))`).Error
	})
	op("kv.write", func(ctx context.Context, a kvArgs) (any, error) {
		return runHeld("write "+a.Key, a.Hold, kvCacheKey(a.NS, a.Key), func() (any, error) {
			return a.Value, kvWrite(ctx, a.NS, a.Key, a.Value, a.Bug)
		})
	})
	op("kv.read", func(ctx context.Context, a kvArgs) (any, error) {
		return runHeld("read "+a.Key, a.Hold, kvCacheKey(a.NS, a.Key), func() (any, error) {
			return kvRead(ctx, a.NS, a.Key)
		})
	})
	// kv.observe reads every key from the table and from Redis. It leaves the
	// in-process layer alone, so observing never warms the cache.
	op("kv.observe", func(ctx context.Context, a kvArgs) (any, error) {
		truth := map[string]string{}
		redis := map[string]any{}
		for _, key := range a.Keys {
			v, err := kvLoad(ctx, a.NS, key)
			if err != nil {
				return nil, err
			}
			truth[key] = v
			redis[key] = nil
			if !redisDown() {
				redis[key] = kvRedis(ctx, a.NS, key)
			}
		}
		return map[string]any{"held": heldLabels(), "down": redisDown(), "redis": redis, "truth": truth}, nil
	})
}
