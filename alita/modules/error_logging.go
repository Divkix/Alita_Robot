package modules

import (
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/utils/helpers"
	"github.com/divkix/Alita_Robot/alita/utils/ratelimit"
)

// logJoinOperationError logs join and greeting failures at debug for expected
// Telegram conditions, warn for Telegram 429s, and error for other failures.
func logJoinOperationError(msg string, err error) {
	if err == nil {
		return
	}
	if helpers.IsExpectedTelegramError(err) {
		log.Debugf("%s: %v", msg, err)
		return
	}
	if _, flooded := ratelimit.RetryAfter(err); flooded {
		log.Warnf("%s: %v", msg, err)
		return
	}
	log.Errorf("%s: %v", msg, err)
}
