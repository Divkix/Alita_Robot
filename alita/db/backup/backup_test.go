package backup

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/admin"
	"github.com/divkix/Alita_Robot/alita/db/antiflood"
	"github.com/divkix/Alita_Robot/alita/db/antiraid"
	"github.com/divkix/Alita_Robot/alita/db/blacklists"
	"github.com/divkix/Alita_Robot/alita/db/captcha"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/connections"
	"github.com/divkix/Alita_Robot/alita/db/disabling"
	"github.com/divkix/Alita_Robot/alita/db/filters"
	"github.com/divkix/Alita_Robot/alita/db/greetings"
	"github.com/divkix/Alita_Robot/alita/db/locks"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/db/notes"
	"github.com/divkix/Alita_Robot/alita/db/pins"
	"github.com/divkix/Alita_Robot/alita/db/reports"
	"github.com/divkix/Alita_Robot/alita/db/rules"
	"github.com/divkix/Alita_Robot/alita/db/warns"
)

// ImportModuleData imports one module's data in its own transaction, the way
// ImportChatData imports each module, without a backup envelope around it.
func ImportModuleData(chatID int64, module string, data interface{}) ([]ImportNotice, error) {
	var notices []ImportNotice
	if err := withBackupTx(func(tx *gorm.DB) ([]string, error) {
		return importModuleData(tx, chatID, module, data, false, &notices)
	}); err != nil {
		return nil, err
	}
	return notices, nil
}

// ClearModuleData clears one module's data in its own transaction, the way
// ClearChatData clears each module.
func ClearModuleData(chatID int64, module string) error {
	return withBackupTx(func(tx *gorm.DB) ([]string, error) {
		return clearModuleData(tx, chatID, module)
	})
}

func skipIfNoDb(t *testing.T) {
	t.Helper()
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
}

// requireCleanImport imports bkp and fails on an error or any notice.
func requireCleanImport(t *testing.T, chatID int64, bkp *BackupFormat, modules []string) {
	t.Helper()
	notices, err := ImportChatData(chatID, bkp, modules)
	require.NoError(t, err)
	require.Empty(t, notices)
}

func TestExportModuleData(t *testing.T) {
	t.Run("ExportModuleData for invalid module", func(t *testing.T) {
		_, err := ExportModuleData(12345, "invalid_module", 0)
		assert.Error(t, err)
	})

	t.Run("ImportModuleData with invalid module", func(t *testing.T) {
		_, err := ImportModuleData(12345, "invalid_module", map[string]interface{}{})
		assert.Error(t, err)
	})

	t.Run("ClearModuleData with invalid module", func(t *testing.T) {
		err := ClearModuleData(12345, "invalid_module")
		assert.Error(t, err)
	})
}

func TestImportModuleDataRejectsMalformedPayloadForEveryModule(t *testing.T) {
	for _, module := range AllExportableModules() {
		t.Run(module, func(t *testing.T) {
			_, err := ImportModuleData(12345, module, "not a backup object")

			require.Error(t, err)
			assert.Contains(t, err.Error(), "invalid")
			assert.Contains(t, err.Error(), "data format")
		})
	}
}

func TestClearModuleDataConnectionsDisablesAllowConnect(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_backup_connections_clear"))
	t.Cleanup(func() {
		if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.ConnectionChatSettings{}).Error; err != nil {
			t.Fatalf("cleanup Delete(ConnectionChatSettings) error: %v", err)
		}
		if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error; err != nil {
			t.Fatalf("cleanup Delete(Chat) error: %v", err)
		}
	})

	_ = connections.GetChatConnectionSetting(chatID)
	if err := connections.ToggleAllowConnect(chatID, true); err != nil {
		t.Fatalf("connections.ToggleAllowConnect() error = %v", err)
	}
	require.True(t, connections.GetChatConnectionSetting(chatID).AllowConnect)

	require.NoError(t, ClearModuleData(chatID, BackupModuleConnections))

	assert.False(t, connections.GetChatConnectionSetting(chatID).AllowConnect)
}

// cleanupBackupChat removes all test data for a chatID across known backup-related tables.
// Uses t.Errorf not t.Fatalf so a failure for one table still attempts the others.
func cleanupBackupChat(t *testing.T, chatID int64) {
	t.Helper()
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.AdminSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting AdminSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.AntifloodSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting AntifloodSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.BlacklistSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting BlacklistSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.CaptchaSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting CaptchaSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.ConnectionChatSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting ConnectionChatSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.DisableSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting DisableSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.DisableChatSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting DisableChatSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.ChatFilters{}).Error; err != nil {
		t.Errorf("cleanup failed deleting ChatFilters: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.GreetingSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting GreetingSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.LockSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting LockSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.NotesSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting NotesSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.Notes{}).Error; err != nil {
		t.Errorf("cleanup failed deleting Notes: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.PinSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting PinSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.ReportChatSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting ReportChatSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.RulesSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting RulesSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.WarnSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting WarnSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.AntiRaidSettings{}).Error; err != nil {
		t.Errorf("cleanup failed deleting AntiRaidSettings: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.ApprovedUsers{}).Error; err != nil {
		t.Errorf("cleanup failed deleting ApprovedUsers: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.Warns{}).Error; err != nil {
		t.Errorf("cleanup failed deleting Warns: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.Reactions{}).Error; err != nil {
		t.Errorf("cleanup failed deleting Reactions: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.FederationChat{}).Error; err != nil {
		t.Errorf("cleanup failed deleting FederationChat: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.LogChannel{}).Error; err != nil {
		t.Errorf("cleanup failed deleting LogChannel: %v", err)
	}
	if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.Chat{}).Error; err != nil {
		t.Errorf("cleanup failed deleting Chat: %v", err)
	}
}

func TestImportChatData_Validation(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_chat_data"))
	t.Cleanup(func() { cleanupBackupChat(t, chatID) })

	invalidBackup := &BackupFormat{
		Version: "", // empty version triggers validation error
		BotName: "OtherBot",
		ChatID:  chatID,
		Modules: []string{"notes"},
		Data:    map[string]interface{}{},
	}

	_, err := ImportChatData(chatID, invalidBackup, []string{"notes"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid backup")
}

func TestImportWarnsDropsUnusableWarnExpiry(t *testing.T) {
	skipIfNoDb(t)

	for _, tc := range []struct {
		name   string
		expiry interface{}
		want   int
	}{
		{name: "shortest", expiry: float64(60), want: 60},
		{name: "longest", expiry: float64(366 * 86400), want: 366 * 86400},
		{name: "too short", expiry: float64(59), want: 0},
		{name: "too long", expiry: float64(366*86400 + 1), want: 0},
		{name: "beyond int32", expiry: 1e12, want: 0},
		{name: "negative", expiry: float64(-60), want: 0},
		// A backup from before warn expiry existed.
		{name: "missing", want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()
			require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_warn_expiry"))
			t.Cleanup(func() { cleanupBackupChat(t, chatID) })
			require.NoError(t, warns.SetWarnExpiry(chatID, 7*86400))

			settings := map[string]interface{}{"warn_limit": float64(3), "warn_mode": "mute"}
			if tc.expiry != nil {
				settings["warn_expiry"] = tc.expiry
			}
			backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleWarns})
			backup.Data[BackupModuleWarns] = map[string]interface{}{"warn_settings": settings}

			requireCleanImport(t, chatID, backup, []string{BackupModuleWarns})
			assert.Equal(t, tc.want, warns.GetWarnSettingContext(t.Context(), chatID).WarnExpiry)
		})
	}
}

func TestImportWarnsDropsUnusableWarnActionTime(t *testing.T) {
	skipIfNoDb(t)

	for _, tc := range []struct {
		name       string
		actionTime float64
		want       int
	}{
		{name: "too short", actionTime: 30, want: 0},
		{name: "longest", actionTime: 366 * 86400, want: 366 * 86400},
		{name: "too long", actionTime: 366*86400 + 1, want: 0},
		{name: "beyond int32", actionTime: 1e12, want: 0},
		{name: "negative", actionTime: -60, want: 0},
		{name: "valid", actionTime: 7200, want: 7200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()
			require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_warn_action_time"))
			t.Cleanup(func() { cleanupBackupChat(t, chatID) })

			backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleWarns})
			backup.Data[BackupModuleWarns] = map[string]interface{}{
				"warn_settings": map[string]interface{}{
					"warn_limit":       float64(3),
					"warn_mode":        "tban",
					"warn_action_time": tc.actionTime,
				},
			}

			requireCleanImport(t, chatID, backup, []string{BackupModuleWarns})
			assert.Equal(t, tc.want, warns.GetWarnSettingContext(t.Context(), chatID).WarnActionTime)
		})
	}
}

// Postgres rejects a warn mode outside chk_warns_mode, which would abort the
// whole import; an unusable or missing mode falls back to the default.
func TestImportWarnsReplacesUnusableWarnMode(t *testing.T) {
	skipIfNoDb(t)

	for _, tc := range []struct {
		name string
		mode string
		want string
	}{
		{name: "ban", mode: "ban", want: "ban"},
		{name: "kick", mode: "kick", want: "kick"},
		{name: "mute", mode: "mute", want: "mute"},
		{name: "tban", mode: "tban", want: "tban"},
		{name: "tmute", mode: "tmute", want: "tmute"},
		{name: "missing", mode: "", want: "mute"},
		{name: "wrong case", mode: "Ban", want: "mute"},
		{name: "unknown", mode: "explode", want: "mute"},
		{name: "warn is not a warn mode", mode: "warn", want: "mute"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()
			require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_warn_mode"))
			t.Cleanup(func() { cleanupBackupChat(t, chatID) })

			settings := map[string]interface{}{"warn_limit": float64(3)}
			if tc.mode != "" {
				settings["warn_mode"] = tc.mode
			}
			backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleWarns})
			backup.Data[BackupModuleWarns] = map[string]interface{}{"warn_settings": settings}

			requireCleanImport(t, chatID, backup, []string{BackupModuleWarns})
			assert.Equal(t, tc.want, warns.GetWarnSettingContext(t.Context(), chatID).WarnMode)
		})
	}
}

// Postgres rejects a blacklist action outside chk_blacklist_action, which would
// abort the whole import; an unusable action falls back to the backup's mode,
// then to the default.
func TestImportBlacklistsReplacesUnusableAction(t *testing.T) {
	skipIfNoDb(t)

	for _, tc := range []struct {
		name   string
		action string
		mode   string
		want   string
	}{
		{name: "valid", action: "tban", mode: "ban", want: "tban"},
		{name: "none", action: "none", want: "none"},
		{name: "unknown uses mode", action: "freeze", mode: "ban", want: "ban"},
		{name: "unknown without mode", action: "freeze", want: "warn"},
		{name: "unknown with unknown mode", action: "freeze", mode: "explode", want: "warn"},
		{name: "missing with unknown mode", mode: "explode", want: "warn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()
			require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_blacklist_action"))
			t.Cleanup(func() { cleanupBackupChat(t, chatID) })

			entry := map[string]interface{}{"word": "spam"}
			if tc.action != "" {
				entry["action"] = tc.action
			}
			payload := map[string]interface{}{"entries": []interface{}{entry}}
			if tc.mode != "" {
				payload["blacklist_mode"] = tc.mode
			}
			backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleBlacklists})
			backup.Data[BackupModuleBlacklists] = payload

			requireCleanImport(t, chatID, backup, []string{BackupModuleBlacklists})
			word := blacklists.GetBlacklistSettings(chatID).Find("spam")
			require.NotNil(t, word)
			assert.Equal(t, tc.want, word.Action)
		})
	}
}

// An export from a release that let chats disable /export and /import keeps
// those rows; importing it must not recreate rows /enable cannot clear.
func TestImportDisablingSkipsBackupCommands(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_disabling_backup_cmds"))
	t.Cleanup(func() { cleanupBackupChat(t, chatID) })

	backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleDisabling})
	backup.Data[BackupModuleDisabling] = map[string]interface{}{
		"commands": []interface{}{
			map[string]interface{}{"command": "rules", "disabled": true},
			map[string]interface{}{"command": "export", "disabled": true},
			map[string]interface{}{"command": "Import", "disabled": true},
		},
	}

	requireCleanImport(t, chatID, backup, []string{BackupModuleDisabling})
	assert.Equal(t, []string{"rules"}, disabling.GetChatDisabledCMDs(chatID))
}

// The admin module's blacklist_mode rewrites every word's action; an unusable
// one is ignored like a missing one instead of aborting the import.
func TestImportAdminIgnoresUnusableBlacklistMode(t *testing.T) {
	skipIfNoDb(t)

	for _, tc := range []struct {
		name string
		mode string
		want string
	}{
		{name: "valid", mode: "ban", want: "ban"},
		{name: "unknown", mode: "explode", want: "mute"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chatID := time.Now().UnixNano()
			require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_admin_blacklist_mode"))
			t.Cleanup(func() { cleanupBackupChat(t, chatID) })
			require.NoError(t, blacklists.AddBlacklist(chatID, "spam"))
			require.NoError(t, blacklists.SetBlacklistAction(chatID, "mute", 0))

			backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleAdmin})
			backup.Data[BackupModuleAdmin] = map[string]interface{}{"blacklist_mode": tc.mode}

			requireCleanImport(t, chatID, backup, []string{BackupModuleAdmin})
			word := blacklists.GetBlacklistSettings(chatID).Find("spam")
			require.NotNil(t, word)
			assert.Equal(t, tc.want, word.Action)
		})
	}
}

func TestClearChatData_SpecificModules(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_clear_specific"))
	t.Cleanup(func() { cleanupBackupChat(t, chatID) })

	require.NoError(t, filters.AddFilter(chatID, "hello", "hi", "", nil, db.TEXT))
	require.NoError(t, antiflood.SetFloodContext(t.Context(), chatID, 5))
	if err := rules.SetChatRules(chatID, "rules text"); err != nil {
		t.Fatalf("rules.SetChatRules() error = %v", err)
	}

	require.NoError(t, ClearChatData(chatID, []string{BackupModuleFilters}))

	assert.Empty(t, filters.GetFiltersList(chatID))
	assert.Equal(t, 5, antiflood.GetFloodContext(t.Context(), chatID).Limit)
	assert.Equal(t, "rules text", rules.GetChatRulesInfo(chatID).Rules)
}

func TestClearChatData_AllModules(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_clear_all"))
	t.Cleanup(func() { cleanupBackupChat(t, chatID) })

	require.NoError(t, filters.AddFilter(chatID, "hello", "hi", "", nil, db.TEXT))
	require.NoError(t, blacklists.AddBlacklist(chatID, "bad"))
	require.NoError(t, antiflood.SetFloodContext(t.Context(), chatID, 5))
	if err := rules.SetChatRules(chatID, "rules text"); err != nil {
		t.Fatalf("rules.SetChatRules() error = %v", err)
	}
	require.NoError(t, captcha.SetCaptchaEnabled(chatID, "test_clear_all", true))
	_ = pins.GetPinData(chatID)
	require.NoError(t, pins.SetAntiChannelPin(chatID, true))
	_ = reports.GetChatReportSettings(chatID)
	_ = admin.GetAdminSettings(chatID)

	require.NoError(t, ClearChatData(chatID, nil))

	assert.Empty(t, filters.GetFiltersList(chatID))
	assert.Len(t, blacklists.GetBlacklistSettings(chatID), 0)
	assert.Equal(t, 0, antiflood.GetFloodContext(t.Context(), chatID).Limit)
	assert.Equal(t, "", rules.GetChatRulesInfo(chatID).Rules)

	captchaSettings, _ := captcha.GetCaptchaSettingsContext(t.Context(), chatID)
	if captchaSettings != nil {
		assert.False(t, captchaSettings.Enabled)
	}

	pin := pins.GetPinData(chatID)
	if pin != nil {
		assert.False(t, pin.AntiChannelPin)
	}
}

func TestClearChatData_InvalidModule(t *testing.T) {
	skipIfNoDb(t)

	err := ClearChatData(12345, []string{"invalid_module"})
	assert.ErrorContains(t, err, "unknown module")
}

func TestClearModuleData_IndividualModules(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_clear_individual"))
	t.Cleanup(func() { cleanupBackupChat(t, chatID) })

	require.NoError(t, filters.AddFilter(chatID, "f", "r", "", nil, db.TEXT))
	require.NoError(t, ClearModuleData(chatID, BackupModuleFilters))
	assert.Empty(t, filters.GetFiltersList(chatID))

	require.NoError(t, blacklists.AddBlacklist(chatID, "badword"))
	require.NoError(t, ClearModuleData(chatID, BackupModuleBlacklists))
	assert.Empty(t, blacklists.GetBlacklistSettings(chatID))

	require.NoError(t, notes.AddNote(chatID, "n1", "c1", "", nil, db.TEXT, false, false, false, true, false, false))
	require.NoError(t, ClearModuleData(chatID, BackupModuleNotes))
	assert.Empty(t, notes.GetNotesList(chatID, true))

	if err := rules.SetChatRules(chatID, "some rules"); err != nil {
		t.Fatalf("rules.SetChatRules() error = %v", err)
	}
	require.NoError(t, ClearModuleData(chatID, BackupModuleRules))
	assert.Equal(t, "", rules.GetChatRulesInfo(chatID).Rules)

	require.NoError(t, warns.SetWarnLimit(chatID, 10))
	require.NoError(t, warns.SetWarnMode(chatID, "ban", 0))
	require.NoError(t, ClearModuleData(chatID, BackupModuleWarns))
	assert.Equal(t, 3, warns.GetWarnSettingContext(t.Context(), chatID).WarnLimit)
	assert.Equal(t, "mute", warns.GetWarnSettingContext(t.Context(), chatID).WarnMode, "a cleared chat falls back to the default mode")

	require.NoError(t, locks.UpdateLock(chatID, " stickers", true))
	require.NoError(t, ClearModuleData(chatID, BackupModuleLocks))
	assert.False(t, locks.GetChatLocks(chatID)[" stickers"])

	require.NoError(t, greetings.SetWelcomeToggle(chatID, true))
	require.NoError(t, ClearModuleData(chatID, BackupModuleGreetings))
	settings := greetings.GetGreetingSettings(chatID)
	if settings != nil && settings.WelcomeSettings != nil {
		assert.True(t, settings.WelcomeSettings.ShouldWelcome, "a cleared chat reads the declared greeting default")
	}

	_ = pins.GetPinData(chatID)
	require.NoError(t, pins.SetAntiChannelPin(chatID, true))
	require.NoError(t, ClearModuleData(chatID, BackupModulePins))
	assert.False(t, pins.GetPinData(chatID).AntiChannelPin)

	_ = reports.GetChatReportSettings(chatID)
	require.NoError(t, reports.SetChatReportStatus(chatID, false))
	require.NoError(t, ClearModuleData(chatID, BackupModuleReports))
	assert.True(t, reports.GetChatReportSettings(chatID).Enabled)

	_, _ = captcha.GetCaptchaSettingsContext(t.Context(), chatID)
	_ = captcha.SetCaptchaEnabled(chatID, "test_clear_individual", true)
	require.NoError(t, ClearModuleData(chatID, BackupModuleCaptcha))
	captchaSettings, _ := captcha.GetCaptchaSettingsContext(t.Context(), chatID)
	if captchaSettings != nil {
		assert.False(t, captchaSettings.Enabled)
	}

	require.NoError(t, antiflood.SetFloodContext(t.Context(), chatID, 8))
	require.NoError(t, ClearModuleData(chatID, BackupModuleAntiflood))
	assert.Equal(t, 0, antiflood.GetFloodContext(t.Context(), chatID).Limit)

	require.NoError(t, antiraid.SetRaidTime(chatID, 60))
	require.NoError(t, antiraid.SetRaidActionTime(chatID, 30))
	require.NoError(t, antiraid.SetAutoAntiRaidThreshold(chatID, 5))
	require.NoError(t, ClearModuleData(chatID, BackupModuleAntiraid))
	cleared := antiraid.GetAntiRaidSettings(chatID)
	assert.Equal(t, 21600, cleared.RaidTime)
	assert.Equal(t, 3600, cleared.RaidActionTime)
	assert.Equal(t, 0, cleared.AutoAntiRaidThreshold)
}

func TestImportChatData_RejectsMissingLegacyModuleData(t *testing.T) {
	skipIfNoDb(t)

	chatID := time.Now().UnixNano()
	require.NoError(t, chats.EnsureChatInDb(chatID, "test_import_missing"))
	t.Cleanup(func() { cleanupBackupChat(t, chatID) })

	backup := NewBackupFormat(chatID, "Test", 1, []string{BackupModuleFilters, BackupModuleNotes})
	backup.Version = legacyFormatVersion
	backup.Data[BackupModuleFilters] = map[string]interface{}{
		"filters": []map[string]interface{}{
			{"chat_id": float64(chatID), "keyword": "k", "filter_reply": "r", "msgtype": float64(db.TEXT)},
		},
	}

	_, err := ImportChatData(chatID, backup, nil)
	require.ErrorContains(t, err, "missing data for module: notes")
	assert.Empty(t, filters.GetFiltersList(chatID))
}
