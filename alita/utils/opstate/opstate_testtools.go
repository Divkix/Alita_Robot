//go:build testtools

package opstate

import (
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/utils/cache"
)

// Clear drops the claim at key unconditionally, whoever owns it, and clears
// this replica's mirror: a deliberate reset, not an owner's conditional
// release. It drops a ClaimAt claim and its fence too. A Redis error is
// logged and the local claim is still dropped.
func Clear(key string) {
	if rdb := cache.GetRedisClient(); rdb != nil {
		if err := rdb.Del(cache.Context, key).Err(); err != nil {
			log.WithError(err).Debugf("[opstate] clear %s failed", key)
		}
	}
	local.clear(key)
}

// clear drops the claim whoever owns it.
func (s *localStore) clear(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.claims, key)
	delete(s.stamps, key)
}
