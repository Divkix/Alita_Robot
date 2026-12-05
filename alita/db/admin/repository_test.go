//go:build testtools

package admin

import (
	"testing"
	"time"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

func skipIfNoDb(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
}

func TestSetAnonAdmin_Toggle(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano() + 3000

	t.Cleanup(func() {
		db.DB.Where("chat_id = ?", chatID).Delete(&models.AdminSettings{})
	})

	settings := GetAdminSettings(chatID)
	if settings == nil {
		t.Fatal("GetAdminSettings() returned nil")
	}
	if settings.AnonAdmin {
		t.Fatal("expected default AnonAdmin=false for new chat")
	}

	if err := SetAnonAdminMode(chatID, true); err != nil {
		t.Fatalf("SetAnonAdminMode(true) error = %v", err)
	}
	settings = GetAdminSettings(chatID)
	if !settings.AnonAdmin {
		t.Fatal("expected AnonAdmin=true after SetAnonAdminMode(true)")
	}

	if err := SetAnonAdminMode(chatID, false); err != nil {
		t.Fatalf("SetAnonAdminMode(false) error = %v", err)
	}
	settings = GetAdminSettings(chatID)
	if settings.AnonAdmin {
		t.Fatal("expected AnonAdmin=false after SetAnonAdminMode(false) -- zero-value UPSERT must persist")
	}
}
