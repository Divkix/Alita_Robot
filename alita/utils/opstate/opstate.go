// Package opstate owns the alita:* operational keyspace: the short-lived
// Redis state behind "do this once" claims, consume-once payloads behind
// callback tokens, and held flags. It replaces the per-feature hand-rolled
// SetNX/sync.Map/GetDel plumbing.
//
// Declared policies, once for every primitive:
//
//   - Key naming: callers pass parts to Key; the "alita:" prefix and the
//     colon joining live here, so feature code never formats a key string.
//   - Redis absent (GetRedisClient() == nil): every primitive falls back to
//     an in-process store local to this replica. Claims degrade to
//     per-replica; stashed payloads are per-replica too. The opstateLocalSweep
//     job drops the store's expired entries.
//   - Atomicity: claims are SET NX PX with an owner token (or an in-process
//     CAS); Consume is GETDEL (or a mutex-serialized local read+delete);
//     Stash/Peek are plain writes/reads.
//   - Ownership: Acquire returns the handle that owns the claim, and Release
//     deletes it only while it still holds that handle's token. A claim that
//     expired and was taken by someone else survives the old owner's
//     Release. Claim is the fire-and-forget wrapper for state no owner
//     releases.
//   - Error policy: Claim/Acquire report ClaimLocal (logged, never silent)
//     when a configured Redis errors; Release logs and still attempts the
//     local token delete; Held reports the local answer on a Redis error;
//     Stash/Consume/Peek return the error to the caller, which owns the
//     user-visible degrade.
//
// ClaimAt and FenceAt are claims stamped with an event's date, for events
// that arrive as copies in episodes a fence ends (a join's updates and the
// leave after it): one Lua script each, the store's mutex without Redis.
//
// Counter, Window, Members and Swap cover the remaining operational shapes:
// an incrementing count with a lifetime, a sorted-set sliding window, a
// set of distinct members with a lifetime, and a compare-and-set on a
// stashed payload. Redis absent they report an error and the caller owns
// the degrade, matching the fail-open sites they replace; Swap alone also
// runs against this replica's local payload store.
//
// These keys sit outside alita:cache:, so CLEAR_CACHE_ON_STARTUP keeps them.
package opstate

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	log "github.com/sirupsen/logrus"
	"github.com/vmihailenco/msgpack/v5"

	"github.com/divkix/Alita_Robot/alita/utils/cache"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
)

// Key builds an operational key: "alita:" + parts joined by ":".
func Key(parts ...any) string {
	strs := make([]string, len(parts))
	for i, p := range parts {
		strs[i] = fmt.Sprint(p)
	}
	return "alita:" + strings.Join(strs, ":")
}

// ClaimResult is the outcome of Claim and Acquire.
type ClaimResult int

const (
	// ClaimLost: the key is already held (by this or another replica).
	ClaimLost ClaimResult = iota
	// ClaimShared: this call won and nothing is degraded — the shared claim
	// through Redis, or the in-process claim when Redis is not configured.
	ClaimShared
	// ClaimLocal: Redis is configured but errored; this replica claimed the
	// key for itself. The claim still excludes duplicates on this replica,
	// also once Redis recovers, until it expires or its owner releases it,
	// but callers that must not act degraded treat it as lost.
	ClaimLocal
)

// localStore is the in-process fallback for every primitive that declares
// one: claimLocal holds the owner token and expiry of this replica's claims;
// payloadLocal holds msgpack'd values for Stash/Consume/Peek/Swap; stamps
// holds the state of ClaimAt and FenceAt.
type localStore struct {
	mu       sync.Mutex
	claims   map[string]localClaim
	payloads map[string]localPayload
	stamps   map[string]localStamp
}

type localClaim struct {
	token string
	exp   time.Time
	// localOnly marks a claim this replica took without Redis, which Redis
	// never saw; a mirror is a copy of a claim Redis holds.
	localOnly bool
}

type localPayload struct {
	data []byte
	exp  time.Time
}

type localStamp struct {
	state stampState
	exp   time.Time
	// localOnly: this replica claimed without Redis, which never saw it.
	localOnly bool
	// missedFence is the latest fence Redis failed to record, 0 when none.
	missedFence int64
}

var local = &localStore{
	claims:   make(map[string]localClaim),
	payloads: make(map[string]localPayload),
	stamps:   make(map[string]localStamp),
}

// localSweepJob drops the local entries that expired. A read drops only the
// expired entry it meets, and most keys are never read again (a join claim, a
// mirrored shared claim, an unconsumed token), so without the sweep the store
// grows by one entry per key for the life of the process.
const localSweepJob = "opstateLocalSweep"

func init() {
	jobs.Register(localSweepJob, 5*time.Minute, func(context.Context) error {
		local.sweep(time.Now())
		return nil
	})
}

// sweep deletes every claim and payload expired at now, by the same
// expiry tests the reads use.
func (s *localStore) sweep(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, c := range s.claims {
		if !now.Before(c.exp) {
			delete(s.claims, key)
		}
	}
	for key, p := range s.payloads {
		if now.After(p.exp) {
			delete(s.payloads, key)
		}
	}
	for key, st := range s.stamps {
		if !now.Before(st.exp) {
			delete(s.stamps, key)
		}
	}
}

// claim writes the claim when the key is free or expired, mirroring SET NX.
func (s *localStore) claim(key, token string, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if c, ok := s.claims[key]; ok && now.Before(c.exp) {
		return false
	}
	s.claims[key] = localClaim{token: token, exp: now.Add(ttl), localOnly: true}
	return true
}

// mirror records a shared claim this replica just won, replacing an expired
// entry or the mirror of an earlier shared claim. It refuses, returning
// false, while a live claim this replica took without Redis holds the key.
func (s *localStore) mirror(key, token string, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if c, ok := s.claims[key]; ok && c.localOnly && now.Before(c.exp) {
		return false
	}
	s.claims[key] = localClaim{token: token, exp: now.Add(ttl)}
	return true
}

// release deletes the claim only while token still owns it.
func (s *localStore) release(key, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.claims[key]; ok && c.token == token {
		delete(s.claims, key)
	}
}

// liveStamp returns the state at key, empty when absent or expired.
func (s *localStore) liveStamp(key string, now time.Time) localStamp {
	if st, ok := s.stamps[key]; ok && now.Before(st.exp) {
		return st
	}
	return localStamp{}
}

// claimAt applies ClaimAt to this replica's state alone. localOnly marks a
// win Redis did not see.
func (s *localStore) claimAt(key string, at int64, ttl time.Duration, localOnly bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	st := s.liveStamp(key, now)
	if !st.state.claimAt(at) {
		return false
	}
	st.exp, st.localOnly = now.Add(ttl), localOnly
	s.stamps[key] = st
	return true
}

// mirrorAt records a ClaimAt Redis just let win. While this replica holds a
// live claim Redis never saw, that state decides instead, and false means
// the call duplicates it.
func (s *localStore) mirrorAt(key string, at int64, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	st := s.liveStamp(key, now)
	if !st.state.claimAt(at) {
		if st.localOnly {
			return false
		}
		st.state.claim = at
	}
	st.exp, st.localOnly = now.Add(ttl), false
	s.stamps[key] = st
	return true
}

// fenceAt records the fence at; missed marks one Redis failed to record.
// Redis keeps the latest fence, so recording one at or after a missed fence
// makes the missed one moot.
func (s *localStore) fenceAt(key string, at int64, ttl time.Duration, missed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	st := s.liveStamp(key, now)
	st.state.fenceAt(at)
	switch {
	case missed && at > st.missedFence:
		st.missedFence = at
	case !missed && at >= st.missedFence:
		st.missedFence = 0
	}
	st.exp = now.Add(ttl)
	s.stamps[key] = st
}

// missedFence returns the latest live fence at key Redis failed to record,
// 0 when none.
func (s *localStore) missedFence(key string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.liveStamp(key, time.Now()).missedFence
}

// fenceSent forgets the missed fence at key once Redis recorded at.
func (s *localStore) fenceSent(key string, at int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.stamps[key]; ok && st.missedFence != 0 && st.missedFence <= at {
		st.missedFence = 0
		s.stamps[key] = st
	}
}

func (s *localStore) held(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.claims[key]
	if !ok {
		return false
	}
	if time.Now().Before(c.exp) {
		return true
	}
	delete(s.claims, key)
	return false
}

func (s *localStore) put(key string, data []byte, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payloads[key] = localPayload{data: data, exp: time.Now().Add(ttl)}
}

// take removes and returns the payload, or nil when absent or expired.
func (s *localStore) take(key string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.payloads[key]
	if !ok {
		return nil
	}
	delete(s.payloads, key)
	if time.Now().After(p.exp) {
		return nil
	}
	return p.data
}

func (s *localStore) peek(key string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.payloads[key]
	if !ok {
		return nil
	}
	if time.Now().After(p.exp) {
		delete(s.payloads, key)
		return nil
	}
	return p.data
}

// swap replaces the payload at key with data when the stored bytes equal
// expectedRaw, or deletes it when data is nil. expectedRaw nil matches only
// an absent or expired key. It mirrors the swapScript compare-and-set.
func (s *localStore) swap(key string, data, expectedRaw []byte, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.payloads[key]
	live := ok && time.Now().Before(p.exp)
	if expectedRaw == nil {
		if live {
			return false
		}
	} else if !live || string(p.data) != string(expectedRaw) {
		return false
	}
	if data == nil {
		delete(s.payloads, key)
		return true
	}
	s.payloads[key] = localPayload{data: data, exp: time.Now().Add(ttl)}
	return true
}

// ClaimHandle is the ownership token behind an Acquire. Only the handle can
// Release the claim, and only while the claim still holds its token, so a
// claim that expired and was taken by someone else is not dropped by the
// previous owner. The zero value's Release is a no-op.
type ClaimHandle struct {
	key   string
	token string
}

// Release frees the claim when this handle still owns it: the Redis
// compare-and-delete script, and the local mirror only while it holds the
// same token. A Redis error is logged and the local token delete is still
// attempted.
func (h ClaimHandle) Release() {
	if h.key == "" {
		return
	}
	if rdb := cache.GetRedisClient(); rdb != nil {
		if err := releaseScript.Run(cache.Context, rdb, []string{h.key}, h.token).Err(); err != nil {
			log.WithError(err).Debugf("[opstate] release %s failed", h.key)
		}
	}
	local.release(h.key, h.token)
}

// releaseScript deletes key only while it still holds the caller's token.
var releaseScript = redis.NewScript(`
if redis.call('get', KEYS[1]) == ARGV[1] then
	return redis.call('del', KEYS[1])
end
return 0
`)

// newClaimToken returns a 128-bit random hex token: the owner mark written
// with the claim and compared on release.
func newClaimToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// Acquire takes key for ttl and returns the handle that owns it: one winner
// across replicas through Redis SET NX with a random token, or this replica
// alone when Redis is absent. A Redis error is logged and degrades to the
// local claim rather than failing the caller silently.
func Acquire(key string, ttl time.Duration) (ClaimHandle, ClaimResult) {
	token, err := newClaimToken()
	if err != nil {
		log.WithError(err).Errorf("[opstate] claim %s: cannot generate owner token", key)
		return ClaimHandle{}, ClaimLost
	}
	handle := ClaimHandle{key: key, token: token}

	if rdb := cache.GetRedisClient(); rdb != nil {
		claimed, err := rdb.SetNX(cache.Context, key, token, ttl).Result()
		if err != nil {
			log.WithError(err).Debugf("[opstate] claim %s failed, claiming locally", key)
			if local.claim(key, token, ttl) {
				return handle, ClaimLocal
			}
			return ClaimHandle{}, ClaimLost
		}
		if claimed {
			if local.mirror(key, token, ttl) {
				return handle, ClaimShared
			}
			// This replica claimed the key while Redis was failing, and
			// Redis never saw it: this call is its duplicate. Hand the
			// shared claim back so the local owner's claim stands.
			if err := releaseScript.Run(cache.Context, rdb, []string{key}, token).Err(); err != nil {
				log.WithError(err).Debugf("[opstate] claim %s: returning the duplicate shared claim failed", key)
			}
			return ClaimHandle{}, ClaimLost
		}
		return ClaimHandle{}, ClaimLost
	}
	if local.claim(key, token, ttl) {
		return handle, ClaimShared
	}
	return ClaimHandle{}, ClaimLost
}

// Claim takes key for ttl and discards the handle: for cooldown-shaped state
// with no owner release. A site that must free the claim on a later error
// path takes Acquire, so its Release cannot free a newer owner's claim.
func Claim(key string, ttl time.Duration) ClaimResult {
	_, result := Acquire(key, ttl)
	return result
}

// Held reports whether key is currently claimed, checking this replica's
// mirror first and Redis when the mirror misses. A Redis error reports the
// local answer.
func Held(key string) bool {
	if local.held(key) {
		return true
	}
	if rdb := cache.GetRedisClient(); rdb != nil {
		if n, err := rdb.Exists(cache.Context, key).Result(); err == nil {
			return n > 0
		}
	}
	return false
}

// stampState is what ClaimAt and FenceAt keep at a key: the stamp of the
// claimed event and of the latest fence, each when present. claimAtScript
// and fenceAtScript are the same rules against a Redis hash (fields c, f).
type stampState struct {
	claim, fence    int64
	claimed, fenced bool
}

// claimAt reports whether an event stamped at wins, and records it if so.
// It wins when nothing is claimed, or when a fence stamped at or after the
// claim and at or before at separates them. The fence it passes is spent.
func (s *stampState) claimAt(at int64) bool {
	if s.claimed && (!s.fenced || s.fence < s.claim || s.fence > at) {
		return false
	}
	s.claim, s.claimed = at, true
	if s.fenced && s.fence <= at {
		s.fenced = false
	}
	return true
}

// fenceAt keeps the latest fence.
func (s *stampState) fenceAt(at int64) {
	if !s.fenced || at > s.fence {
		s.fence, s.fenced = at, true
	}
}

// ClaimAt claims key for an event stamped at (a Unix date), for events that
// come as copies and in episodes a fence ends: the updates of one join and
// the leave after it. It wins when key holds no claim, or when a FenceAt
// stamped at or after the claimed event and at or before at separates them,
// which starts a new episode and spends the fence. Every other call loses:
// a copy of the claimed event, or of an event before the fence. Stamps of
// one second do not order events, so at a tie the fence lets a claim win,
// risking a duplicate rather than losing a new episode. Each win sets ttl
// on key.
//
// Redis and the local store follow Acquire's policies: a Redis error claims
// on this replica and reports ClaimLocal, and that claim keeps deciding
// until it expires even once Redis answers again, so a caller that acts on
// ClaimLocal does not act twice when a copy comes after the outage.
func ClaimAt(key string, at int64, ttl time.Duration) ClaimResult {
	if rdb := cache.GetRedisClient(); rdb != nil {
		// A fence Redis missed during an outage reaches it before the claim
		// it may let win.
		if fence := local.missedFence(key); fence != 0 {
			if err := fenceAtScript.Run(cache.Context, rdb, []string{key}, fence, int64(ttl/time.Millisecond)).Err(); err == nil {
				local.fenceSent(key, fence)
			}
		}
		won, err := claimAtScript.Run(cache.Context, rdb, []string{key}, at, int64(ttl/time.Millisecond)).Int()
		if err != nil {
			log.WithError(err).Debugf("[opstate] claim %s failed, claiming locally", key)
			if local.claimAt(key, at, ttl, true) {
				return ClaimLocal
			}
			return ClaimLost
		}
		if won == 1 && local.mirrorAt(key, at, ttl) {
			return ClaimShared
		}
		return ClaimLost
	}
	if local.claimAt(key, at, ttl, false) {
		return ClaimShared
	}
	return ClaimLost
}

// FenceAt ends the episode at key at the stamp at (a leave), keeping the
// latest fence: a later ClaimAt stamped at or after it wins past the claim,
// and one before it still loses. It drops no claim. Each call sets ttl on
// key. A Redis error is logged and the fence is still recorded locally; this
// replica's next ClaimAt on key sends it to Redis first, so the claim Redis
// holds does not outlast the episode once Redis answers again.
func FenceAt(key string, at int64, ttl time.Duration) {
	missed := false
	if rdb := cache.GetRedisClient(); rdb != nil {
		if err := fenceAtScript.Run(cache.Context, rdb, []string{key}, at, int64(ttl/time.Millisecond)).Err(); err != nil {
			log.WithError(err).Debugf("[opstate] fence %s failed", key)
			missed = true
		}
	}
	local.fenceAt(key, at, ttl, missed)
}

var claimAtScript = redis.NewScript(`
local at = tonumber(ARGV[1])
local c = tonumber(redis.call('HGET', KEYS[1], 'c'))
local f = tonumber(redis.call('HGET', KEYS[1], 'f'))
if c and (not f or f < c or f > at) then
	return 0
end
redis.call('HSET', KEYS[1], 'c', ARGV[1])
if f and f <= at then
	redis.call('HDEL', KEYS[1], 'f')
end
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`)

var fenceAtScript = redis.NewScript(`
local f = tonumber(redis.call('HGET', KEYS[1], 'f'))
if not f or tonumber(ARGV[1]) > f then
	redis.call('HSET', KEYS[1], 'f', ARGV[1])
end
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1
`)

// Stash stores v behind key for ttl. Without Redis the payload lives in
// this replica's local store.
func Stash[T any](key string, v T, ttl time.Duration) error {
	data, err := msgpack.Marshal(v)
	if err != nil {
		return fmt.Errorf("opstate stash %s: %w", key, err)
	}
	if rdb := cache.GetRedisClient(); rdb != nil {
		if err := rdb.Set(cache.Context, key, data, ttl).Err(); err != nil {
			return fmt.Errorf("opstate stash %s: %w", key, err)
		}
		return nil
	}
	local.put(key, data, ttl)
	return nil
}

// Delete drops the state at key on Redis and this replica's local payload
// store, best-effort: Redis errors are ignored. Claims are untouched —
// Clear and Release own those. For cleanup paths, not for consume semantics.
func Delete(key string) {
	if rdb := cache.GetRedisClient(); rdb != nil {
		_ = rdb.Del(cache.Context, key).Err()
	}
	local.mu.Lock()
	delete(local.payloads, key)
	local.mu.Unlock()
}

// readPayload fetches the raw bytes at key for op ("consume" or "peek"),
// taking it through getdel when op is consume. A missing or expired key
// returns (nil, nil); storage failures return the error.
func readPayload(key, op string) ([]byte, error) {
	consume := op == "consume"
	if rdb := cache.GetRedisClient(); rdb != nil {
		var b []byte
		var err error
		if consume {
			b, err = rdb.GetDel(cache.Context, key).Bytes()
		} else {
			b, err = rdb.Get(cache.Context, key).Bytes()
		}
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("opstate %s %s: %w", op, key, err)
		}
		return b, nil
	}
	if consume {
		return local.take(key), nil
	}
	return local.peek(key), nil
}

// Consume reads and deletes the payload at key in one step: GETDEL against
// Redis, a mutex-serialized local take without it. A missing or expired key
// returns (nil, nil); a decode failure returns the error.
func Consume[T any](key string) (*T, error) {
	raw, err := readPayload(key, "consume")
	if err != nil || raw == nil {
		return nil, err
	}
	var v T
	if err := msgpack.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("opstate consume %s: %w", key, err)
	}
	return &v, nil
}

// Peek reads the payload at key without deleting it.
func Peek[T any](key string) (*T, error) {
	raw, err := readPayload(key, "peek")
	if err != nil || raw == nil {
		return nil, err
	}
	var v T
	if err := msgpack.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("opstate peek %s: %w", key, err)
	}
	return &v, nil
}

// NewToken returns a short random token for stash keys.
func NewToken() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// CounterAdd increments the counter at key through Redis and returns the
// new count — the INCR + EXPIRE-on-first shape: the first increment after
// the key appears or expires sets its TTL. Without Redis, or on a Redis
// error, it returns an error and the caller owns the degrade.
func CounterAdd(key string, ttl time.Duration) (int64, error) {
	rdb := cache.GetRedisClient()
	if rdb == nil {
		return 0, errors.New("opstate: counter requires Redis")
	}
	n, err := counterScript.Run(cache.Context, rdb, []string{key}, int64(ttl/time.Second)).Int64()
	if err != nil {
		return 0, fmt.Errorf("opstate counter %s: %w", key, err)
	}
	return n, nil
}

var counterScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
if n == 1 then
	redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return n
`)

// WindowAdd records member at score now in the sorted set at key, drops
// entries older than now-window and, when max is positive, trims the set
// to max members, all in one atomic step. It returns the number of
// members already inside the window (before this add) and the payloads of
// the members still in the window, oldest first, excluding the member just
// added — at most recentMax of them when recentMax is positive, all of
// them otherwise. payload may be empty; it is what recent carries back.
//
// Members are stored as "<score>\x00<member>\x00<payload>" so one set serves
// both the count and the remembered payloads. Without Redis, or on a Redis
// error, it returns an error: the callers it replaces failed open
// (untracked joins, unjudged sender history), so Window does not invent a
// per-replica window.
func WindowAdd(key string, now time.Time, window time.Duration, member, payload string, max, recentMax int) (int64, []string, error) {
	rdb := cache.GetRedisClient()
	if rdb == nil {
		return 0, nil, errors.New("opstate: window requires Redis")
	}
	score := now.UnixMilli()
	stored := strconv.FormatInt(score, 10) + "\x00" + member
	if payload != "" {
		stored += "\x00" + payload
	}
	out, err := windowScript.Run(
		cache.Context, rdb, []string{key},
		score, stored, now.Add(-window).UnixMilli(), int64(window/time.Second), max, recentMax,
	).Result()
	if err != nil {
		return 0, nil, fmt.Errorf("opstate window %s: %w", key, err)
	}
	values, ok := out.([]any)
	if !ok || len(values) == 0 {
		return 0, nil, nil
	}
	prior, _ := values[0].(int64)
	recent := make([]string, 0, len(values)-1)
	for _, v := range values[1:] {
		if s, ok := v.(string); ok {
			recent = append(recent, s)
		}
	}
	return prior, recent, nil
}

var windowScript = redis.NewScript(`
local cutoff = tonumber(ARGV[3])
redis.call('ZREMRANGEBYSCORE', KEYS[1], 0, cutoff)
local prior = redis.call('ZCARD', KEYS[1])
redis.call('ZADD', KEYS[1], ARGV[1], ARGV[2])
if tonumber(ARGV[5]) > 0 then
	redis.call('ZREMRANGEBYRANK', KEYS[1], 0, -tonumber(ARGV[5]) - 1)
end
redis.call('EXPIRE', KEYS[1], ARGV[4])
local members = redis.call('ZRANGE', KEYS[1], 0, -1, 'REV')
local recent = {}
for i = 1, #members do
	local m = members[i]
	if m ~= ARGV[2] then
		local sep = string.find(m, '\0', 1, true)
		if sep then
			local rest = string.sub(m, sep + 1)
			local psep = string.find(rest, '\0', 1, true)
			if psep then
				recent[#recent + 1] = string.sub(rest, psep + 1)
			end
		end
	end
	if tonumber(ARGV[6]) > 0 and #recent >= tonumber(ARGV[6]) then
		break
	end
end
local out = {prior}
for i = #recent, 1, -1 do out[#out + 1] = recent[i] end
return out
`)

// MembersAdd records member in the set at key and returns the set's size
// after the add, refreshing the set's TTL to ttl on every call — the shape
// of "count distinct things seen during a window that slides with use".
// Without Redis or on a Redis error it returns an error: the probation
// counter it replaces failed open, so Members does not count in-process.
func MembersAdd(key, member string, ttl time.Duration) (int64, error) {
	rdb := cache.GetRedisClient()
	if rdb == nil {
		return 0, errors.New("opstate: members requires Redis")
	}
	pipe := rdb.TxPipeline()
	pipe.SAdd(cache.Context, key, member)
	pipe.Expire(cache.Context, key, ttl)
	card := pipe.SCard(cache.Context, key)
	if _, err := pipe.Exec(cache.Context); err != nil {
		return 0, fmt.Errorf("opstate members %s: %w", key, err)
	}
	return card.Val(), nil
}

// Swap is a compare-and-set on the payload at key: when the stored bytes
// equal the msgpack encoding of expected it stores the msgpack encoding of
// to (deleting the key when to is nil) and returns true; otherwise it
// changes nothing and returns false. expected nil matches only an absent
// key. ttl applies to the stored value; ignored when to is nil.
//
// Without Redis the swap runs against this replica's local payload store,
// serialized by the store's mutex.
func Swap(key string, to, expected any, ttl time.Duration) (bool, error) {
	var expectedRaw, data []byte
	var err error
	if expected != nil {
		if expectedRaw, err = msgpack.Marshal(expected); err != nil {
			return false, fmt.Errorf("opstate swap %s: %w", key, err)
		}
	}
	if to != nil {
		if data, err = msgpack.Marshal(to); err != nil {
			return false, fmt.Errorf("opstate swap %s: %w", key, err)
		}
	}

	if rdb := cache.GetRedisClient(); rdb != nil {
		argv := []any{""}
		if expectedRaw != nil {
			argv[0] = expectedRaw
		}
		argv = append(argv, "")
		if data != nil {
			argv[1] = data
		}
		argv = append(argv, int64(ttl/time.Millisecond))
		n, err := swapScript.Run(cache.Context, rdb, []string{key}, argv...).Int()
		if err != nil {
			return false, fmt.Errorf("opstate swap %s: %w", key, err)
		}
		return n == 1, nil
	}
	return local.swap(key, data, expectedRaw, ttl), nil
}

var swapScript = redis.NewScript(`
local current = redis.call('GET', KEYS[1])
if ARGV[1] == '' then
	if current ~= false then return 0 end
elseif current ~= ARGV[1] then
	return 0
end
if ARGV[2] == '' then
	redis.call('DEL', KEYS[1])
else
	redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3])
end
return 1
`)
