package modules

import (
	"errors"
	"testing"

	log "github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
)

// Expected Telegram conditions on a join, bare or wrapped, are logged at
// debug; anything else stays at error level, and a nil error logs nothing.
func TestLogJoinOperationErrorLevel(t *testing.T) {
	previous := log.GetLevel()
	log.SetLevel(log.DebugLevel)
	t.Cleanup(func() { log.SetLevel(previous) })

	for _, tc := range []struct {
		err  error
		want log.Level
	}{
		{errors.New("unable to sendMessage: Bad Request: TOPIC_CLOSED"), log.DebugLevel},
		{errors.New("join welcome failed: failed to send text to chat -1001 at errors/errors.go:60 in errors.Wrapf: unable to sendMessage: Bad Request: TOPIC_CLOSED"), log.DebugLevel},
		{errors.New("bot lacks permission to send messages"), log.DebugLevel},
		{errors.New("join welcome failed: bot lacks permission to send messages"), log.DebugLevel},
		{errors.New("unable to sendPhoto: Forbidden: bot was kicked from the group chat"), log.DebugLevel},
		{errors.New("connection reset by peer"), log.ErrorLevel},
		{err: nil},
	} {
		hook := logrustest.NewGlobal()
		logJoinOperationError("Failed to process new member join", tc.err)
		entry := hook.LastEntry()
		hook.Reset()
		switch {
		case tc.err == nil && entry != nil:
			t.Errorf("nil error logged %q at %s, want nothing", entry.Message, entry.Level)
		case tc.err != nil && entry == nil:
			t.Errorf("logJoinOperationError(%q) logged nothing", tc.err)
		case tc.err != nil && entry.Level != tc.want:
			t.Errorf("logJoinOperationError(%q) logged at %s, want %s", tc.err, entry.Level, tc.want)
		}
	}
}
