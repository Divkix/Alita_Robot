//go:build testtools

package antiraid

import (
	"strings"
	"testing"
	"time"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
)

func skipIfNoDb(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
}

// Each setter persists its value, and a later zero must reach the row rather
// than be skipped as a zero value.
func TestAntiRaidSettersPersistValueAndZero(t *testing.T) {
	skipIfNoDb(t)

	for _, tc := range []struct {
		name   string
		value  int
		set    func(chatID int64, value int) error
		stored func(models.AntiRaidSettings) int
	}{
		{"raid time", 10800, SetRaidTime, func(s models.AntiRaidSettings) int { return s.RaidTime }},
		{"raid action time", 1800, SetRaidActionTime, func(s models.AntiRaidSettings) int { return s.RaidActionTime }},
		{"auto threshold", 5, SetAutoAntiRaidThreshold, func(s models.AntiRaidSettings) int { return s.AutoAntiRaidThreshold }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()
			t.Cleanup(func() {
				if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.AntiRaidSettings{}).Error; err != nil {
					t.Fatalf("cleanup failed: %v", err)
				}
			})

			for _, value := range []int{tc.value, 0} {
				if err := tc.set(chatID, value); err != nil {
					t.Fatalf("set(%d) error = %v", value, err)
				}
				var settings models.AntiRaidSettings
				if err := db.DB.Where("chat_id = ?", chatID).First(&settings).Error; err != nil {
					t.Fatalf("query error: %v", err)
				}
				if got := tc.stored(settings); got != value {
					t.Fatalf("stored value = %d, want %d", got, value)
				}
			}
		})
	}
}

func TestAntiRaidSettersRejectNegativeValues(t *testing.T) {
	t.Parallel()

	chatID := time.Now().UnixNano()
	tests := []struct {
		name               string
		call               func() error
		expectedErrMessage string
	}{
		{name: "raid time", call: func() error { return SetRaidTime(chatID, -1) }, expectedErrMessage: "raid time must be non-negative"},
		{name: "raid action time", call: func() error { return SetRaidActionTime(chatID, -1) }, expectedErrMessage: "raid action time must be non-negative"},
		{name: "auto threshold", call: func() error { return SetAutoAntiRaidThreshold(chatID, -1) }, expectedErrMessage: "threshold must be non-negative"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatal("expected negative value error, got nil")
			}
			if !strings.Contains(err.Error(), tc.expectedErrMessage) {
				t.Fatalf("error = %v, want substring %q", err, tc.expectedErrMessage)
			}
		})
	}
}

func TestGetAntiRaidSettingsWithRecord(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	t.Cleanup(func() {
		if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.AntiRaidSettings{}).Error; err != nil {
			t.Fatalf("cleanup failed: %v", err)
		}
	})

	updates := map[string]any{
		"chat_id":                 chatID,
		"raid_time":               7200,
		"raid_action_time":        1800,
		"auto_antiraid_threshold": 3,
	}
	if err := db.DB.Where("chat_id = ?", chatID).Assign(updates).FirstOrCreate(&models.AntiRaidSettings{}).Error; err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	settings := GetAntiRaidSettings(chatID)
	if settings == nil {
		t.Fatal("expected settings, got nil")
	}
	if settings.RaidTime != 7200 {
		t.Fatalf("expected RaidTime=7200, got %d", settings.RaidTime)
	}
	if settings.RaidActionTime != 1800 {
		t.Fatalf("expected RaidActionTime=1800, got %d", settings.RaidActionTime)
	}
	if settings.AutoAntiRaidThreshold != 3 {
		t.Fatalf("expected AutoAntiRaidThreshold=3, got %d", settings.AutoAntiRaidThreshold)
	}
}

func TestAntiRaidSettingsCacheInvalidation(t *testing.T) {
	skipIfNoDb(t)
	cache.SetupTestMemoryMarshaler(t)

	chatID := time.Now().UnixNano()
	t.Cleanup(func() {
		if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.AntiRaidSettings{}).Error; err != nil {
			t.Fatalf("cleanup failed: %v", err)
		}
	})

	if err := SetRaidTime(chatID, 3600); err != nil {
		t.Fatalf("SetRaidTime failed: %v", err)
	}

	first := GetAntiRaidSettings(chatID)
	if first.RaidTime != 3600 {
		t.Fatalf("expected cached RaidTime=3600, got %d", first.RaidTime)
	}

	// Direct DB update to simulate external change; the cache is now stale
	if err := db.DB.Model(&models.AntiRaidSettings{}).Where("chat_id = ?", chatID).Update("raid_time", 10800).Error; err != nil {
		t.Fatalf("direct DB update failed: %v", err)
	}

	stale := GetAntiRaidSettings(chatID)
	if stale.RaidTime != 3600 {
		t.Fatalf("expected stale cached RaidTime=3600, got %d", stale.RaidTime)
	}

	if err := SetRaidTime(chatID, 10800); err != nil {
		t.Fatalf("SetRaidTime(10800) failed: %v", err)
	}

	fresh := GetAntiRaidSettings(chatID)
	if fresh.RaidTime != 10800 {
		t.Fatalf("expected RaidTime=10800 after cache invalidation, got %d", fresh.RaidTime)
	}
}
