package blacklists

import (
	"testing"
	"time"

	"github.com/divkix/Alita_Robot/alita/db"
)

func skipIfNoDb(t *testing.T) {
	t.Helper()
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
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
