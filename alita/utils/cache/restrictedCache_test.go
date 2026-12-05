package cache

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/eko/gocache/lib/v4/store"

	"github.com/divkix/Alita_Robot/alita/config"
	"github.com/divkix/Alita_Robot/alita/utils/constants"
)

func TestMain(m *testing.M) {
	redisServer, err := miniredis.Run()
	if err != nil {
		fmt.Printf("[cache tests] start miniredis: %v\n", err)
		os.Exit(1)
	}
	config.AppConfig.RedisAddress = redisServer.Addr()
	config.AppConfig.RedisURL = ""
	config.AppConfig.RedisPassword = ""
	config.AppConfig.RedisDB = 0

	if err := InitCache(); err != nil {
		fmt.Printf("[cache tests] initialize cache: %v\n", err)
		redisServer.Close()
		os.Exit(1)
	}

	exitCode := m.Run()
	if client := GetRedisClient(); client != nil {
		_ = client.Close()
	}
	redisServer.Close()
	os.Exit(exitCode)
}

func skipIfNoCache(t *testing.T) {
	t.Helper()
	if GetMarshal() == nil {
		t.Skip("requires Redis connection")
	}
}

func TestMarkChatRestricted(t *testing.T) {
	skipIfNoCache(t)

	const chatID = int64(-1001618764357)
	defer func() { MarkChatNotRestrictedIfOlder(chatID, time.Now()) }()

	MarkChatRestricted(chatID)

	if restricted, _ := IsChatRestrictedState(chatID); !restricted {
		t.Errorf("IsChatRestricted(%d) = false, want true after MarkChatRestricted", chatID)
	}

	MarkChatNotRestrictedIfOlder(chatID, time.Now())
	if restricted, _ := IsChatRestrictedState(chatID); restricted {
		t.Errorf("IsChatRestricted(%d) = true after MarkChatNotRestricted, want false", chatID)
	}
}

func TestIsChatRestricted_WithinProbeTTL(t *testing.T) {
	skipIfNoCache(t)

	const chatID = int64(-10099921)
	defer func() { MarkChatNotRestrictedIfOlder(chatID, time.Now()) }()

	err := GetMarshal().Set(
		Context,
		restrictedChatKey(chatID),
		time.Now().Add(-(constants.RestrictedProbeInterval / 2)).Format(time.RFC3339),
		store.WithExpiration(constants.RestrictedCacheTTL),
	)
	if err != nil {
		t.Fatalf("failed to seed restricted cache: %v", err)
	}

	if restricted, _ := IsChatRestrictedState(chatID); !restricted {
		t.Fatal("IsChatRestricted should return true within probe TTL")
	}
}

func TestIsChatRestricted_ProbeSingleFlight(t *testing.T) {
	skipIfNoCache(t)

	const chatID = int64(-10099923)
	defer func() { MarkChatNotRestrictedIfOlder(chatID, time.Now()) }()

	err := GetMarshal().Set(
		Context,
		restrictedChatKey(chatID),
		time.Now().Add(-constants.RestrictedProbeInterval-time.Second).Format(time.RFC3339),
		store.WithExpiration(constants.RestrictedCacheTTL),
	)
	if err != nil {
		t.Fatalf("failed to seed restricted cache: %v", err)
	}

	if restricted, _ := IsChatRestrictedState(chatID); restricted {
		t.Fatal("first check after probe interval should allow probe attempt")
	}

	if restricted, _ := IsChatRestrictedState(chatID); !restricted {
		t.Fatal("second check should be blocked while probe lock is active")
	}
}

func TestIsChatRestricted_StatsIncrementHit(t *testing.T) {
	skipIfNoCache(t)

	const chatID = int64(-10099940)
	MarkChatRestricted(chatID)
	defer func() { MarkChatNotRestrictedIfOlder(chatID, time.Now()) }()

	baseHits, _ := GetRestrictedCacheStats()

	if restricted, _ := IsChatRestrictedState(chatID); !restricted {
		t.Fatal("IsChatRestricted should return true for marked chat")
	}

	hits, _ := GetRestrictedCacheStats()
	if hits-baseHits != 1 {
		t.Errorf("expected hits delta=1, got %d", hits-baseHits)
	}
}

func TestIsChatRestricted_StatsIncrementMiss(t *testing.T) {
	skipIfNoCache(t)

	const chatID = int64(-10099950) // never marked

	_, baseMisses := GetRestrictedCacheStats()

	if restricted, _ := IsChatRestrictedState(chatID); restricted {
		t.Fatal("IsChatRestricted should return false for unknown chat")
	}

	_, misses := GetRestrictedCacheStats()
	if misses-baseMisses != 1 {
		t.Errorf("expected misses delta=1, got %d", misses-baseMisses)
	}
}

func TestIsChatRestricted_NilMarshal_ReturnsFalse(t *testing.T) {
	orig := GetMarshal()
	SetMarshal(nil)
	defer func() { SetMarshal(orig) }()

	if restricted, _ := IsChatRestrictedState(-999); restricted {
		t.Error("IsChatRestricted with nil marshaler should return false")
	}
}
