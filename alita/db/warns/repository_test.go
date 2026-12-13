package warns

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m,
		&models.WarnSettings{},
		&models.Warns{},
		&models.WarnEntry{},
		&models.GreetingSettings{},
		&models.ChatFilters{},
		&models.AdminSettings{},
		&models.BlacklistSettings{},
		&models.PinSettings{},
		&models.ReportChatSettings{},
		&models.ReportUserSettings{},
		&models.DevSettings{},
		&models.ChannelSettings{},
		&models.AntifloodSettings{},
		&models.ConnectionSettings{},
		&models.ConnectionChatSettings{},
		&models.DisableSettings{},
		&models.DisableChatSettings{},
		&models.RulesSettings{},
		&models.LockSettings{},
		&models.NotesSettings{},
		&models.Notes{},
		&models.CaptchaSettings{},
		&models.CaptchaAttempts{},
		&models.StoredMessages{},
		&models.CaptchaMutedUsers{},
		&models.ApprovedUsers{},
		&models.AntiRaidSettings{},
	))
}

func skipIfNoDb(t *testing.T) {
	t.Helper()
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
}

func TestCheckWarnSettings_Defaults(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	if err := chats.EnsureChatInDb(chatID, "test-warn-defaults"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	settings := GetWarnSettingContext(t.Context(), chatID)
	if settings == nil {
		t.Fatalf("GetWarnSetting() returned nil")
	}
	if settings.WarnLimit != 3 {
		t.Fatalf("expected default WarnLimit=3, got %d", settings.WarnLimit)
	}
	if settings.WarnMode != "mute" {
		t.Fatalf("expected default WarnMode='mute', got %q", settings.WarnMode)
	}
}

func TestWarnUserCreatesMissingParentRows(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("user_id = ?", userID).Delete(&models.User{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	numWarns, reasons, err := WarnUser(userID, chatID, models.WarnEntry{Reason: "first"})
	if err != nil {
		t.Fatalf("WarnUser() error = %v", err)
	}
	if numWarns != 1 || len(reasons) != 1 {
		t.Fatalf("WarnUser() = (%d, %v), want one persisted warning", numWarns, reasons)
	}
	if err := db.DB.Where("chat_id = ?", chatID).First(&models.Chat{}).Error; err != nil {
		t.Fatalf("chat parent row missing: %v", err)
	}
	if err := db.DB.Where("user_id = ?", userID).First(&models.User{}).Error; err != nil {
		t.Fatalf("user parent row missing: %v", err)
	}
}

func TestGetWarnsDoesNotInsertForMissingUser(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	userID := chatID + 1
	if err := chats.EnsureChatInDb(chatID, "test-warns-missing-user"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		InvalidateWarnCaches(userID, chatID)
		_ = db.DB.Where("user_id = ? AND chat_id = ?", userID, chatID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	// A failed insert also leaves no row, and GetWarnsContext does not return its error.
	const callback = "test_get_warns_unexpected_insert"
	create := db.DB.Callback().Create()
	if err := create.After("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == (models.Warns{}).TableName() {
			t.Errorf("GetWarnsContext() attempted to insert into warns_users (error: %v)", tx.Error)
		}
	}); err != nil {
		t.Fatalf("register create callback: %v", err)
	}
	t.Cleanup(func() { _ = create.Remove(callback) })

	if count, entries := GetWarnsContext(t.Context(), userID, chatID); count != 0 || len(entries) != 0 {
		t.Errorf("GetWarnsContext() = (%d, %v), want zero warnings and no entries", count, entries)
	}
	var rows int64
	if err := db.DB.Model(&models.Warns{}).Where("user_id = ? AND chat_id = ?", userID, chatID).Count(&rows).Error; err != nil {
		t.Fatalf("count warning rows: %v", err)
	}
	if rows != 0 {
		t.Errorf("found %d warning rows after reading, want 0", rows)
	}
}

func TestResetWarns(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1

	if err := chats.EnsureChatInDb(chatID, "test-reset-warns"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	_, _, _ = WarnUser(userID, chatID, models.WarnEntry{Reason: "a"})
	_, _, _ = WarnUser(userID, chatID, models.WarnEntry{Reason: "b"})
	_, _, _ = WarnUser(userID, chatID, models.WarnEntry{Reason: "c"})

	numBefore, _ := GetWarnsContext(t.Context(), userID, chatID)
	if numBefore != 3 {
		t.Fatalf("expected 3 warns before reset, got %d", numBefore)
	}

	ok, err := ResetUserWarns(userID, chatID)
	if err != nil {
		t.Fatalf("ResetUserWarns() error = %v", err)
	}
	if !ok {
		t.Fatalf("ResetUserWarns() returned false")
	}

	numAfter, reasons := GetWarnsContext(t.Context(), userID, chatID)
	if numAfter != 0 {
		t.Fatalf("expected 0 warns after reset, got %d", numAfter)
	}
	if len(reasons) != 0 {
		t.Fatalf("expected 0 reasons after reset, got %d", len(reasons))
	}
}

func TestWarnSettingsSetters(t *testing.T) {
	skipIfNoDb(t)

	cases := []struct {
		name  string
		set   func(chatID int64) error
		check func(*models.WarnSettings) bool
		want  string
	}{
		{
			name:  "limit",
			set:   func(id int64) error { return SetWarnLimit(id, 5) },
			check: func(s *models.WarnSettings) bool { return s.WarnLimit == 5 },
			want:  "WarnLimit=5",
		},
		{
			name:  "mode",
			set:   func(id int64) error { return SetWarnMode(id, "ban", 0) },
			check: func(s *models.WarnSettings) bool { return s.WarnMode == "ban" },
			want:  "WarnMode=ban",
		},
		{
			name:  "timed mode",
			set:   func(id int64) error { return SetWarnMode(id, "tban", 3600) },
			check: func(s *models.WarnSettings) bool { return s.WarnMode == "tban" && s.WarnActionTime == 3600 },
			want:  "WarnMode=tban WarnActionTime=3600",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()

			if err := chats.EnsureChatInDb(chatID, "test-set-warn-"+tc.name); err != nil {
				t.Fatalf("EnsureChatInDb() error = %v", err)
			}
			t.Cleanup(func() {
				_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
				_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
			})

			if err := tc.set(chatID); err != nil {
				t.Fatalf("set failed: %v", err)
			}

			settings := GetWarnSettingContext(t.Context(), chatID)
			if !tc.check(settings) {
				t.Fatalf("expected %s, got %+v", tc.want, settings)
			}
		})
	}
}

func TestWarnWithEmptyReason(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1

	if err := chats.EnsureChatInDb(chatID, "test-warn-empty-reason"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	numWarns, reasons, err := WarnUser(userID, chatID, models.WarnEntry{Reason: ""})
	if err != nil {
		t.Fatalf("WarnUser() error = %v", err)
	}
	if numWarns != 1 {
		t.Fatalf("expected numWarns=1, got %d", numWarns)
	}
	if len(reasons) != 1 {
		t.Fatalf("expected 1 reason even for empty reason, got %d", len(reasons))
	}
	// Empty reason should be stored as a default "No Reason" placeholder
	if reasons[0].Reason == "" {
		t.Fatalf("expected a non-empty placeholder for empty reason, got empty string")
	}
}

func TestWarnReasonTruncationPreservesUTF8(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1

	if err := chats.EnsureChatInDb(chatID, "test-warn-utf8-reason"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	_, reasons, err := WarnUser(userID, chatID, models.WarnEntry{Reason: strings.Repeat("a", 2999) + "界"})
	if err != nil {
		t.Fatalf("WarnUser() error = %v", err)
	}
	if len(reasons) != 1 || len(reasons[0].Reason) > 3000 || !utf8.ValidString(reasons[0].Reason) {
		t.Fatalf("truncated reasons = %+v, want one valid UTF-8 reason of at most 3000 bytes", reasons)
	}
}

func TestResetWarns_NoWarns(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1

	if err := chats.EnsureChatInDb(chatID, "test-reset-no-warns"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	ok, err := ResetUserWarns(userID, chatID)
	if err != nil {
		t.Fatalf("ResetUserWarns() error = %v", err)
	}
	if ok {
		t.Fatalf("ResetUserWarns() returned true when no warns exist, expected false")
	}
}

// A user whose warns were all removed, or who was only looked up, is not
// warned: /resetallwarns finds no one to reset and /resetwarns reports that
// it removed nothing.
func TestUsersWithoutWarnsAreNotWarned(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID, removed, lookedUp := base, base+1, base+2
	if err := chats.EnsureChatInDb(chatID, "test-users-without-warns"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	if err := user.EnsureUserInDb(lookedUp, "", ""); err != nil {
		t.Fatalf("EnsureUserInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnEntry{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	if _, _, err := WarnUser(removed, chatID, models.WarnEntry{Reason: "a"}); err != nil {
		t.Fatalf("WarnUser() error = %v", err)
	}
	if ok, err := RemoveWarn(removed, chatID); err != nil || !ok {
		t.Fatalf("RemoveWarn() = %v, %v; want true, nil", ok, err)
	}
	if n, _ := GetWarnsContext(t.Context(), lookedUp, chatID); n != 0 {
		t.Fatalf("GetWarnsContext() = %d warns, want 0", n)
	}

	if count := GetAllChatWarns(chatID); count != 0 {
		t.Fatalf("GetAllChatWarns() = %d, want 0 warned users", count)
	}
	for _, userID := range []int64{removed, lookedUp} {
		if ok, err := ResetUserWarns(userID, chatID); err != nil || ok {
			t.Fatalf("ResetUserWarns(%d) = %v, %v; want false, nil", userID, ok, err)
		}
	}
}

func TestSequentialMultipleWarns(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1

	if err := chats.EnsureChatInDb(chatID, "test-sequential-warns"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	const total = 5
	for i := range total {
		_, _, _ = WarnUser(userID, chatID, models.WarnEntry{Reason: fmt.Sprintf("reason %d", i)})
	}

	numWarns, reasons := GetWarnsContext(t.Context(), userID, chatID)
	if numWarns != total {
		t.Fatalf("expected %d warns after sequential inserts, got %d", total, numWarns)
	}
	if len(reasons) != total {
		t.Fatalf("expected %d reasons after sequential inserts, got %d", total, len(reasons))
	}
}

func TestResetAllChatWarns(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID1 := base + 1
	userID2 := base + 2

	if err := chats.EnsureChatInDb(chatID, "test-reset-all-chat-warns"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	_, _, _ = WarnUser(userID1, chatID, models.WarnEntry{Reason: "a"})
	_, _, _ = WarnUser(userID2, chatID, models.WarnEntry{Reason: "b"})

	if count := GetAllChatWarns(chatID); count != 2 {
		t.Fatalf("GetAllChatWarns() before reset = %d, want 2 warned users", count)
	}
	if err := ResetAllChatWarns(chatID); err != nil {
		t.Fatalf("ResetAllChatWarns() error = %v", err)
	}

	count := GetAllChatWarns(chatID)
	if count != 0 {
		t.Fatalf("expected 0 warns after ResetAllChatWarns, got %d", count)
	}
}

func TestWarnUserCreatesSettingsWithDefaultMode(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	userID := chatID + 1

	if err := chats.EnsureChatInDb(chatID, "test-warn-default-mode"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	// WarnUser is the first operation — no prior GetWarnSettingContext call — so it
	// must create the WarnSettings row itself inside its transaction.
	_, _, _ = WarnUser(userID, chatID, models.WarnEntry{Reason: "trigger settings creation"})

	var settings models.WarnSettings
	if err := db.DB.Where("chat_id = ?", chatID).First(&settings).Error; err != nil {
		t.Fatalf("WarnSettings row not found after WarnUser: %v", err)
	}
	if settings.WarnMode != "mute" {
		t.Fatalf("expected WarnMode='mute' when WarnUser creates the settings row, got %q", settings.WarnMode)
	}
}

func TestRemoveWarn_NoWarns(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1

	if err := chats.EnsureChatInDb(chatID, "test-remove-warn-none"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	removed, err := RemoveWarn(userID, chatID)
	if err != nil {
		t.Fatalf("RemoveWarn() error = %v", err)
	}
	if removed {
		t.Fatalf("expected RemoveWarn=false when user has no warns")
	}
}

func TestConcurrentWarnAndRemovePreserveCount(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	chatID := base
	userID := base + 1
	if err := chats.EnsureChatInDb(chatID, "concurrent-warns"); err != nil {
		t.Fatalf("EnsureChatInDb() error = %v", err)
	}
	if err := user.EnsureUserInDb(userID, "concurrent-warns", "Concurrent"); err != nil {
		t.Fatalf("EnsureUserInDb() error = %v", err)
	}
	t.Cleanup(func() {
		_ = db.DB.Where("chat_id = ? AND user_id = ?", chatID, userID).Delete(&models.Warns{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error
		_ = db.DB.Where("user_id = ?", userID).Delete(&models.User{}).Error
		_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
	})

	const operations = 10
	for i := range operations {
		if _, _, err := WarnUser(userID, chatID, models.WarnEntry{Reason: fmt.Sprintf("seed %d", i)}); err != nil {
			t.Fatalf("WarnUser(seed %d) error = %v", i, err)
		}
	}

	start := make(chan struct{})
	removed := make(chan bool, operations)
	removeErrs := make(chan error, operations)
	warnErrs := make(chan error, operations)
	var workers sync.WaitGroup
	workers.Add(operations * 2)
	for i := range operations {
		go func(i int) {
			defer workers.Done()
			<-start
			_, _, err := WarnUser(userID, chatID, models.WarnEntry{Reason: fmt.Sprintf("concurrent %d", i)})
			warnErrs <- err
		}(i)
		go func() {
			defer workers.Done()
			<-start
			ok, err := RemoveWarn(userID, chatID)
			removed <- ok
			removeErrs <- err
		}()
	}
	close(start)
	workers.Wait()
	close(removed)
	close(removeErrs)
	close(warnErrs)

	for err := range warnErrs {
		if err != nil {
			t.Errorf("concurrent WarnUser() error = %v", err)
		}
	}
	for err := range removeErrs {
		if err != nil {
			t.Errorf("concurrent RemoveWarn() error = %v", err)
		}
	}

	for ok := range removed {
		if !ok {
			t.Fatal("concurrent RemoveWarn() returned false")
		}
	}
	numWarns, reasons := GetWarnsContext(t.Context(), userID, chatID)
	if numWarns != operations || len(reasons) != operations {
		t.Fatalf("warn state = (%d, %d reasons), want (%d, %d)", numWarns, len(reasons), operations, operations)
	}
}
