package blacklists

import (
	"maps"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

func skipIfNoDb(t *testing.T) {
	t.Helper()
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
}

// runBeforeBlacklistInsert runs fn in its own goroutine before the next
// INSERT into blacklists. The insert waits until fn returns or 200 ms pass,
// since a call that waits for the inserting transaction never returns first.
// The returned func waits for fn.
func runBeforeBlacklistInsert(t *testing.T, fn func()) (wait func()) {
	t.Helper()
	const name = "test:before_blacklist_insert"
	var armed atomic.Bool
	armed.Store(true)
	done := make(chan struct{})
	if err := db.DB.Callback().Create().Before("gorm:create").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table != "blacklists" || !armed.CompareAndSwap(true, false) {
			return
		}
		go func() {
			defer close(done)
			fn()
		}()
		select {
		case <-done:
		case <-time.After(200 * time.Millisecond):
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.DB.Callback().Create().Remove(name) })
	return func() {
		if armed.Load() {
			t.Fatal("no INSERT into blacklists ran")
		}
		<-done
	}
}

// One chat's adds and /blaction run one at a time. An add copies the action
// it read, so a /blaction between that read and its insert left the words
// with two actions, and a word added during a bulk add failed the bulk add
// on the unique index.
func TestBlacklistWritesOfOneChatRunOneAtATime(t *testing.T) {
	skipIfNoDb(t)
	newChat := func(t *testing.T) int64 {
		chatID := -time.Now().UnixNano()
		if err := db.DB.Create(&models.Chat{ChatId: chatID, ChatName: "blacklist test"}).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = RemoveAllBlacklist(chatID)
			_ = db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error
		})
		return chatID
	}
	rows := func(t *testing.T, chatID int64) map[string]string {
		var stored []models.BlacklistSettings
		if err := db.DB.Where("chat_id = ?", chatID).Find(&stored).Error; err != nil {
			t.Fatal(err)
		}
		actions := map[string]string{}
		for _, row := range stored {
			actions[row.Word] = row.Action
		}
		return actions
	}

	t.Run("action set during an add", func(t *testing.T) {
		chatID := newChat(t)
		if err := AddBlacklist(chatID, "w1"); err != nil {
			t.Fatal(err)
		}
		wait := runBeforeBlacklistInsert(t, func() {
			if err := SetBlacklistAction(chatID, "ban", 0); err != nil {
				t.Errorf("SetBlacklistAction: %v", err)
			}
		})
		if err := AddBlacklist(chatID, "w2"); err != nil {
			t.Fatal(err)
		}
		wait()
		if got, want := rows(t, chatID), map[string]string{"w1": "ban", "w2": "ban"}; !maps.Equal(got, want) {
			t.Fatalf("words and actions = %v, want %v", got, want)
		}
	})

	t.Run("word added during a bulk add", func(t *testing.T) {
		chatID := newChat(t)
		// It fails on the unique index once it has waited for the bulk add.
		wait := runBeforeBlacklistInsert(t, func() { _ = AddBlacklist(chatID, "w1") })
		if err := AddBlacklistBulk(chatID, []string{"w1", "w2"}); err != nil {
			t.Fatalf("AddBlacklistBulk: %v", err)
		}
		wait()
		if got, want := rows(t, chatID), map[string]string{"w1": "warn", "w2": "warn"}; !maps.Equal(got, want) {
			t.Fatalf("words and actions = %v, want %v", got, want)
		}
	})
}

func TestAddBlacklistTrigger(t *testing.T) {
	skipIfNoDb(t)

	chatID := -time.Now().UnixNano()

	t.Cleanup(func() {
		_ = RemoveAllBlacklist(chatID)
	})

	if err := AddBlacklist(chatID, "BadWord"); err != nil {
		t.Fatalf("AddBlacklist() error = %v", err)
	}

	settings := GetBlacklistSettings(chatID)
	if len(settings) != 1 {
		t.Fatalf("expected 1 blacklist entry, got %d", len(settings))
	}
	if settings[0].Word != "badword" {
		t.Fatalf("expected trigger lowercased to %q, got %q", "badword", settings[0].Word)
	}
	if settings[0].Action != "warn" {
		t.Fatalf("expected default Action='warn', got %q", settings[0].Action)
	}
}

func TestRemoveBlacklistTrigger(t *testing.T) {
	skipIfNoDb(t)

	chatID := -time.Now().UnixNano()

	t.Cleanup(func() {
		_ = RemoveAllBlacklist(chatID)
	})

	if err := AddBlacklist(chatID, "remove-me"); err != nil {
		t.Fatalf("AddBlacklist() error = %v", err)
	}
	if err := AddBlacklist(chatID, "keep-me"); err != nil {
		t.Fatalf("AddBlacklist() error = %v", err)
	}

	if err := RemoveBlacklist(chatID, "remove-me"); err != nil {
		t.Fatalf("RemoveBlacklist() error = %v", err)
	}

	settings := GetBlacklistSettings(chatID)
	for _, s := range settings {
		if s.Word == "remove-me" {
			t.Fatalf("expected 'remove-me' to be deleted from blacklist")
		}
	}

	found := false
	for _, s := range settings {
		if s.Word == "keep-me" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'keep-me' to still be in blacklist")
	}
}
