//go:build testtools

package cache

import (
	"fmt"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/divkix/Alita_Robot/alita/utils/constants"
)

func withMemoryMarshaler(t *testing.T) {
	SetupTestMemoryMarshaler(t)
}

func TestAdminCacheRoundTripWithMemoryStore(t *testing.T) {
	withMemoryMarshaler(t)

	const chatID = int64(-100123)
	firstAdmin := gotgbot.MergedChatMember{
		Status: "administrator",
		User:   gotgbot.User{Id: 10, FirstName: "First Admin"},
	}
	secondAdmin := gotgbot.MergedChatMember{
		Status: "administrator",
		User:   gotgbot.User{Id: 11, FirstName: "Second Admin"},
	}
	adminCache := AdminCache{
		ChatId:   chatID,
		UserInfo: []gotgbot.MergedChatMember{firstAdmin, secondAdmin},
		Cached:   true,
	}

	if err := GetMarshal().Set(Context, fmt.Sprintf("alita:cache:adminCache:%d", chatID), adminCache); err != nil {
		t.Fatalf("cache set: %v", err)
	}

	found, gotCache := GetAdminCacheList(chatID)
	if !found || !gotCache.Cached || gotCache.ChatId != chatID {
		t.Fatalf("GetAdminCacheList() = (%v, %+v), want cached chat %d", found, gotCache, chatID)
	}

	found, gotMember := GetAdminCacheUser(chatID, 10)
	if !found || gotMember.User.Id != 10 {
		t.Fatalf("GetAdminCacheUser(first admin) = (%v, %+v), want user 10", found, gotMember)
	}

	found, gotMember = GetAdminCacheUser(chatID, 11)
	if !found || gotMember.User.Id != 11 {
		t.Fatalf("GetAdminCacheUser(second admin) = (%v, %+v), want user 11", found, gotMember)
	}

	found, gotMember = GetAdminCacheUser(chatID, 42)
	if found || gotMember.User.Id != 0 {
		t.Fatalf("GetAdminCacheUser(missing) = (%v, %+v), want miss", found, gotMember)
	}

	InvalidateAdminCache(chatID)
	if found, _ := GetAdminCacheList(chatID); found {
		t.Fatal("GetAdminCacheList() found cache after InvalidateAdminCache")
	}
}

func TestClearAllCachesFailsWithoutRedis(t *testing.T) {
	withMemoryMarshaler(t)

	if err := ClearAllCaches(); err == nil {
		t.Fatal("ClearAllCaches() error = nil, want redis client not initialized")
	}
}

func TestIsChatRestrictedAllowsMalformedAndStaleEntriesWithMemoryStore(t *testing.T) {
	withMemoryMarshaler(t)

	const malformedChatID = int64(-100457)
	if err := GetMarshal().Set(Context, restrictedChatKey(malformedChatID), "not-a-timestamp"); err != nil {
		t.Fatalf("cache set malformed: %v", err)
	}
	if IsChatRestricted(malformedChatID) {
		t.Fatal("IsChatRestricted(malformed timestamp) = true, want false")
	}

	const staleChatID = int64(-100458)
	stale := time.Now().Add(-constants.RestrictedProbeInterval - time.Second).Format(time.RFC3339)
	if err := GetMarshal().Set(Context, restrictedChatKey(staleChatID), stale); err != nil {
		t.Fatalf("cache set stale: %v", err)
	}
	if IsChatRestricted(staleChatID) {
		t.Fatal("IsChatRestricted(stale timestamp without Redis lock) = true, want false")
	}
}
