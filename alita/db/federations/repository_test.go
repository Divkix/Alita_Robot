package federations

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

func TestFederationLifecycle(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	ownerID := time.Now().UnixNano()
	t.Cleanup(func() {
		if fed := GetFedByOwner(ownerID); fed != nil {
			_ = DeleteFederation(fed.FedID)
		}
		_ = db.DB.Where("user_id = ?", ownerID).Delete(&models.User{}).Error
	})

	fed, err := CreateFederation(ownerID, "  Test Fed  ")
	if err != nil {
		t.Fatalf("CreateFederation: %v", err)
	}
	if fed.Name != "Test Fed" {
		t.Fatalf("name = %q, want trimmed", fed.Name)
	}
	if GetFed(fed.FedID) == nil {
		t.Fatal("GetFed returned nil")
	}
	if got := GetFedByOwner(ownerID); got == nil || got.FedID != fed.FedID {
		t.Fatal("GetFedByOwner mismatch")
	}
	if _, err := CreateFederation(ownerID, "other"); !errors.Is(err, ErrAlreadyOwnsFed) {
		t.Fatalf("second federation for same owner should fail: %v", err)
	}

	renamed, err := RenameFederation(ownerID, "Renamed")
	if err != nil || renamed.Name != "Renamed" {
		t.Fatalf("RenameFederation: %v name=%q", err, renamed.Name)
	}

	chatID := -time.Now().UnixNano()
	if err := chats.EnsureChatInDb(chatID, "fed chat"); err != nil {
		t.Fatalf("EnsureChatInDb: %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})
	if err := JoinFed(chatID, "fed chat", fed.FedID); err != nil {
		t.Fatalf("JoinFed: %v", err)
	}
	if GetChatFed(chatID) == nil {
		t.Fatal("GetChatFed nil after join")
	}
	if err := SetQuietFed(chatID, true); err != nil {
		t.Fatalf("SetQuietFed: %v", err)
	}
	if !GetChatFed(chatID).Quiet {
		t.Fatal("quiet not persisted")
	}

	other := time.Now().UnixNano() + 1
	if err := PromoteFedAdmin(fed.FedID, other); err != nil {
		t.Fatalf("PromoteFedAdmin: %v", err)
	}
	if !IsFedAdmin(fed.FedID, other) {
		t.Fatal("promoted user is not admin")
	}

	ban, created, err := Fban(fed.FedID, other+5, ownerID, "spam")
	if err != nil || !created || ban.Reason != "spam" {
		t.Fatalf("Fban: created=%v err=%v ban=%+v", created, err, ban)
	}
	found, source := FindBanInFedTree(fed.FedID, other+5)
	if found == nil || source != fed.FedID {
		t.Fatalf("FindBanInFedTree = %+v %s", found, source)
	}
	if err := Unfban(fed.FedID, other+5); err != nil {
		t.Fatalf("Unfban: %v", err)
	}
	if GetFedBan(fed.FedID, other+5) != nil {
		t.Fatal("ban still present after unfban")
	}

	if err := LeaveFed(chatID); err != nil {
		t.Fatalf("LeaveFed: %v", err)
	}
	if GetChatFed(chatID) != nil {
		t.Fatal("membership remained after leave")
	}
	if err := DeleteFederation(fed.FedID); err != nil {
		t.Fatalf("DeleteFederation: %v", err)
	}
	if GetFed(fed.FedID) != nil {
		t.Fatal("federation survived delete")
	}
}

func TestFederationSubscriptions(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	ownerA := time.Now().UnixNano()
	ownerB := ownerA + 1
	a, err := CreateFederation(ownerA, "A")
	if err != nil {
		t.Fatalf("create A: %v", err)
	}
	b, err := CreateFederation(ownerB, "B")
	if err != nil {
		t.Fatalf("create B: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteFederation(a.FedID)
		_ = DeleteFederation(b.FedID)
	})
	if err := SubscribeFed(a.FedID, b.FedID); err != nil {
		t.Fatalf("SubscribeFed: %v", err)
	}
	if err := SubscribeFed(a.FedID, a.FedID); err == nil {
		t.Fatal("self-subscribe should fail")
	}
	if _, _, err := Fban(b.FedID, 4242, ownerB, "from B"); err != nil {
		t.Fatalf("Fban B: %v", err)
	}
	found, source := FindBanInFedTree(a.FedID, 4242)
	if found == nil || source != b.FedID {
		t.Fatalf("expected subscribed ban from B, got %+v %s", found, source)
	}
	if err := UnsubscribeFed(a.FedID, b.FedID); err != nil {
		t.Fatalf("UnsubscribeFed: %v", err)
	}
	found, _ = FindBanInFedTree(a.FedID, 4242)
	if found != nil {
		t.Fatal("ban still visible after unsubscribe")
	}
}

// Subscriptions of one federation made at once stop at the cap.
func TestConcurrentSubscriptionsStopAtTheCap(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	owner := time.Now().UnixNano()
	subscriber, err := CreateFederation(owner, "subscriber")
	if err != nil {
		t.Fatalf("create subscriber: %v", err)
	}
	t.Cleanup(func() { _ = DeleteFederation(subscriber.FedID) })
	targets := make([]string, maxFedSubs+3)
	for i := range targets {
		target, err := CreateFederation(owner+1+int64(i), "target")
		if err != nil {
			t.Fatalf("create target %d: %v", i, err)
		}
		t.Cleanup(func() { _ = DeleteFederation(target.FedID) })
		targets[i] = target.FedID
	}

	var wg sync.WaitGroup
	var subscribed atomic.Int32
	for _, target := range targets {
		wg.Go(func() {
			switch err := SubscribeFed(subscriber.FedID, target); {
			case err == nil:
				subscribed.Add(1)
			case !errors.Is(err, ErrSubLimit):
				t.Errorf("SubscribeFed: %v", err)
			}
		})
	}
	wg.Wait()
	var stored int64
	if err := db.DB.Model(&models.FederationSub{}).Where("fed_id = ?", subscriber.FedID).Count(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored != maxFedSubs || subscribed.Load() != maxFedSubs {
		t.Fatalf("%d subscriptions stored, %d reported; want the cap, %d", stored, subscribed.Load(), maxFedSubs)
	}
}

// Fbans of one user sent at once report one new ban; the rest find it.
func TestConcurrentFbansReportOneNewBan(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	owner := time.Now().UnixNano()
	fed, err := CreateFederation(owner, "fban")
	if err != nil {
		t.Fatalf("create federation: %v", err)
	}
	t.Cleanup(func() { _ = DeleteFederation(fed.FedID) })

	var wg sync.WaitGroup
	var created atomic.Int32
	start := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			<-start
			_, isNew, err := Fban(fed.FedID, owner+1, owner, "spam")
			if err != nil {
				t.Errorf("Fban: %v", err)
			}
			if isNew {
				created.Add(1)
			}
		})
	}
	close(start)
	wg.Wait()
	if n := created.Load(); n != 1 {
		t.Fatalf("%d fbans reported a new ban, want 1", n)
	}
	if _, isNew, err := Fban(fed.FedID, owner+1, owner, "flood"); err != nil || isNew {
		t.Fatalf("Fban of a banned user = new %v, %v; want false, nil", isNew, err)
	}
	if ban := GetFedBan(fed.FedID, owner+1); ban == nil || ban.Reason != "flood" {
		t.Fatalf("ban after the second fban = %+v, want reason flood", ban)
	}
}

func TestFederationAdminFlagsAndImport(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	ownerID := time.Now().UnixNano() + 50
	adminID := ownerID + 1
	memberID := ownerID + 2
	fed, err := CreateFederation(ownerID, "Admin Flags Fed")
	if err != nil {
		t.Fatalf("CreateFederation: %v", err)
	}
	t.Cleanup(func() { _ = DeleteFederation(fed.FedID) })

	if err := PromoteFedAdmin(fed.FedID, ownerID); err == nil {
		t.Fatal("promoting the owner should fail")
	}
	if err := PromoteFedAdmin(fed.FedID, adminID); err != nil {
		t.Fatalf("PromoteFedAdmin: %v", err)
	}
	if err := PromoteFedAdmin(fed.FedID, adminID); err == nil {
		t.Fatal("second promote should fail")
	}
	listed := ListFedsForAdmin(adminID)
	if len(listed) != 1 || listed[0].FedID != fed.FedID {
		t.Fatalf("ListFedsForAdmin = %+v", listed)
	}
	owned := ListFedsForAdmin(ownerID)
	if len(owned) != 1 || owned[0].FedID != fed.FedID {
		t.Fatalf("owner ListFedsForAdmin = %+v", owned)
	}

	if err := SetRequireReason(fed.FedID, true); err != nil {
		t.Fatalf("SetRequireReason: %v", err)
	}
	if err := SetNotifyOwner(fed.FedID, false); err != nil {
		t.Fatalf("SetNotifyOwner: %v", err)
	}
	if err := SetFedLogChat(fed.FedID, -100123); err != nil {
		t.Fatalf("SetFedLogChat: %v", err)
	}
	updated := GetFed(fed.FedID)
	if updated == nil || !updated.RequireReason || updated.NotifyOwner || updated.LogChatID != -100123 {
		t.Fatalf("updated flags = %+v", updated)
	}
	if err := SetFedLogChat(fed.FedID, 0); err != nil {
		t.Fatalf("clear SetFedLogChat: %v", err)
	}
	if GetFed(fed.FedID).LogChatID != 0 {
		t.Fatal("log chat id not cleared")
	}

	written, err := ImportBans(fed.FedID, []models.FederationBan{
		{UserID: memberID, Reason: "import"},
		{UserID: 0, Reason: "skip"},
	})
	if err != nil || written != 1 {
		t.Fatalf("ImportBans written=%d err=%v", written, err)
	}
	if CountFedBans(fed.FedID) != 1 {
		t.Fatalf("CountFedBans = %d", CountFedBans(fed.FedID))
	}
	bans, err := ListFedBans(fed.FedID)
	if err != nil || len(bans) != 1 || bans[0].UserID != memberID {
		t.Fatalf("ListFedBans = %+v err=%v", bans, err)
	}
	userBans, err := ListUserFedBans(memberID)
	if err != nil || len(userBans) != 1 {
		t.Fatalf("ListUserFedBans = %+v err=%v", userBans, err)
	}

	if err := DemoteFedAdmin(fed.FedID, adminID); err != nil {
		t.Fatalf("DemoteFedAdmin: %v", err)
	}
	if IsFedAdmin(fed.FedID, adminID) {
		t.Fatal("demoted admin still has access")
	}
	if err := DemoteFedAdmin(fed.FedID, adminID); err == nil {
		t.Fatal("demoting a missing admin should fail")
	}
}

func TestFederationChatMembershipHelpers(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	ownerID := time.Now().UnixNano() + 90
	memberID := ownerID + 3
	fed, err := CreateFederation(ownerID, "Chat Helpers Fed")
	if err != nil {
		t.Fatalf("CreateFederation: %v", err)
	}
	t.Cleanup(func() { _ = DeleteFederation(fed.FedID) })

	chatID := -time.Now().UnixNano()
	otherChatID := chatID - 1
	withoutUserID := chatID - 2
	chatIDs := []int64{chatID, otherChatID, withoutUserID}
	if err := chats.EnsureChatInDb(chatID, "member chat"); err != nil {
		t.Fatalf("EnsureChatInDb: %v", err)
	}
	for _, id := range []int64{otherChatID, withoutUserID} {
		if err := chats.EnsureChatInDb(id, "member chat"); err != nil {
			t.Fatalf("EnsureChatInDb(%d): %v", id, err)
		}
	}
	t.Cleanup(func() {
		if err := db.DB.Where("chat_id IN ?", chatIDs).Delete(&models.ChatMember{}).Error; err != nil {
			t.Errorf("delete chat members: %v", err)
		}
		if err := db.DB.Where("chat_id IN ?", chatIDs).Delete(&models.Chat{}).Error; err != nil {
			t.Errorf("delete chats: %v", err)
		}
	})
	for _, id := range []int64{chatID, otherChatID} {
		if err := chats.AddChatMember(id, memberID); err != nil {
			t.Fatalf("AddChatMember(%d): %v", id, err)
		}
	}
	if err := chats.AddChatMember(withoutUserID, memberID+99); err != nil {
		t.Fatalf("AddChatMember(other user): %v", err)
	}
	if err := JoinFed(chatID, "member chat", fed.FedID); err != nil {
		t.Fatalf("JoinFed: %v", err)
	}
	if CountFedChats(fed.FedID) != 1 {
		t.Fatalf("CountFedChats = %d", CountFedChats(fed.FedID))
	}
	ids, err := ListFedChatIDs(fed.FedID)
	if err != nil || len(ids) != 1 || ids[0] != chatID {
		t.Fatalf("ListFedChatIDs = %v err=%v", ids, err)
	}
	found, err := ChatsContainingUser(memberID, chatIDs)
	if err != nil || !slices.Equal(found, []int64{otherChatID, chatID}) {
		t.Fatalf("ChatsContainingUser = %v err=%v, want %v", found, err, []int64{otherChatID, chatID})
	}
	found, err = ChatsContainingUser(memberID+99, chatIDs)
	if err != nil || !slices.Equal(found, []int64{withoutUserID}) {
		t.Fatalf("unexpected membership %v err=%v", found, err)
	}
	if found, err := ChatsContainingUser(memberID, nil); found != nil || err != nil {
		t.Fatalf("empty chat list should return nil, nil: %v %v", found, err)
	}

	otherOwner := ownerID + 10
	other, err := CreateFederation(otherOwner, "Other Fed")
	if err != nil {
		t.Fatalf("CreateFederation other: %v", err)
	}
	t.Cleanup(func() { _ = DeleteFederation(other.FedID) })
	if err := JoinFed(chatID, "member chat", other.FedID); !errors.Is(err, ErrAlreadyJoined) {
		t.Fatalf("joining a second federation should fail: %v", err)
	}
	if err := JoinFed(chatID, "member chat", fed.FedID); err != nil {
		t.Fatalf("idempotent JoinFed: %v", err)
	}

	longName := strings.Repeat("n", 80)
	renamed, err := RenameFederation(ownerID, longName)
	if err != nil || len(renamed.Name) != 64 {
		t.Fatalf("long rename name=%q err=%v", renamed.Name, err)
	}
}

func TestChatsContainingUserReturnsQueryErrors(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	name := "test:fail_chats_containing_user"
	injected := errors.New("injected chats query failure")
	if err := db.DB.Callback().Query().Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == "chat_members" {
			_ = tx.AddError(injected)
		}
	}); err != nil {
		t.Fatalf("register failing query callback: %v", err)
	}
	t.Cleanup(func() { _ = db.DB.Callback().Query().Remove(name) })

	found, err := ChatsContainingUser(42, []int64{-1, -2})
	if !errors.Is(err, injected) {
		t.Fatalf("ChatsContainingUser error = %v, want injected failure", err)
	}
	if found != nil {
		t.Fatalf("ChatsContainingUser = %v, want nil on error", found)
	}
}

func TestGetChatFedAndBanNegativeCache(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	chatID := -time.Now().UnixNano()
	if GetChatFed(chatID) != nil {
		t.Fatal("missing chat membership should be nil")
	}
	if GetChatFed(chatID) != nil {
		t.Fatal("negative-cached chat membership should stay nil")
	}

	ownerID := time.Now().UnixNano()
	fed, err := CreateFederation(ownerID, "cache fed")
	if err != nil {
		t.Fatalf("CreateFederation: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteFederation(fed.FedID)
		_ = db.DB.Where("user_id = ?", ownerID).Delete(&models.User{}).Error
	})
	missingUser := ownerID + 99
	if GetFedBan(fed.FedID, missingUser) != nil {
		t.Fatal("missing ban should be nil")
	}
	if GetFedBan(fed.FedID, missingUser) != nil {
		t.Fatal("negative-cached ban should stay nil")
	}
	if found, _ := FindBanInFedTree(fed.FedID, missingUser); found != nil {
		t.Fatal("FindBanInFedTree should miss after negative cache")
	}
}

func TestDeleteFederationInvalidatesBanAndSubscriberCaches(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
	ownerA := time.Now().UnixNano()
	ownerB := ownerA + 1
	a, err := CreateFederation(ownerA, "delete-src")
	if err != nil {
		t.Fatalf("CreateFederation A: %v", err)
	}
	b, err := CreateFederation(ownerB, "delete-sub")
	if err != nil {
		t.Fatalf("CreateFederation B: %v", err)
	}
	t.Cleanup(func() {
		_ = DeleteFederation(a.FedID)
		_ = DeleteFederation(b.FedID)
		_ = db.DB.Where("user_id IN ?", []int64{ownerA, ownerB}).Delete(&models.User{}).Error
	})

	bannedUser := ownerA + 50
	if _, _, err := Fban(a.FedID, bannedUser, ownerA, "cached"); err != nil {
		t.Fatalf("Fban: %v", err)
	}
	if GetFedBan(a.FedID, bannedUser) == nil {
		t.Fatal("expected ban to be readable before delete")
	}
	if err := SubscribeFed(b.FedID, a.FedID); err != nil {
		t.Fatalf("SubscribeFed: %v", err)
	}
	subs := ListSubscribedFedIDs(b.FedID)
	if len(subs) != 1 || subs[0] != a.FedID {
		t.Fatalf("ListSubscribedFedIDs = %v, want [%s]", subs, a.FedID)
	}

	if err := DeleteFederation(a.FedID); err != nil {
		t.Fatalf("DeleteFederation: %v", err)
	}
	if GetFedBan(a.FedID, bannedUser) != nil {
		t.Fatal("cached ban survived DeleteFederation")
	}
	if found, _ := FindBanInFedTree(b.FedID, bannedUser); found != nil {
		t.Fatal("subscriber still sees deleted federation ban")
	}
	if got := ListSubscribedFedIDs(b.FedID); len(got) != 0 {
		t.Fatalf("subscriber fed_subs cache = %v, want empty after target delete", got)
	}
}
