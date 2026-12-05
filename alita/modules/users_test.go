package modules

import (
	"sync"
	"testing"
	"time"
)

func TestShouldUpdateKeyStillThrottlesWithoutTimers(t *testing.T) {
	m := &sync.Map{}
	key := int64(42)
	state := [2]string{"user", "User"}
	interval := time.Minute

	if !shouldUpdateKey(m, key, state, interval) {
		t.Fatal("first call should allow an update")
	}
	if shouldUpdateKey(m, key, state, interval) {
		t.Fatal("immediate second call should be throttled")
	}

	m.Store(key, throttleEntry{at: time.Now().Add(-2 * interval), state: state})
	if !shouldUpdateKey(m, key, state, interval) {
		t.Fatal("call after interval elapsed should allow an update")
	}
}

func TestShouldUpdateKeyBypassesIntervalWhenStateChanges(t *testing.T) {
	m := &sync.Map{}
	key := int64(42)
	interval := time.Hour
	original := [2]string{"user", "User"}
	renamed := [2]string{"user", "Renamed User"}

	if !shouldUpdateKey(m, key, original, interval) {
		t.Fatal("first call should allow an update")
	}
	if !shouldUpdateKey(m, key, renamed, interval) {
		t.Fatal("changed state inside the interval should bypass the throttle")
	}
	if shouldUpdateKey(m, key, renamed, interval) {
		t.Fatal("repeating the new state inside the interval should be throttled")
	}
	if !shouldUpdateKey(m, key, original, interval) {
		t.Fatal("reverting to the old state should bypass the throttle")
	}
}

func TestSpawnAsyncUpdateRecoversPanics(t *testing.T) {
	ran := make(chan struct{})
	spawnAsyncUpdate(func() {
		close(ran)
		panic("async writer panic")
	})
	DrainUsersAsyncWrites()
	select {
	case <-ran:
	default:
		t.Fatal("async update did not run")
	}
}
