package disabling

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

// noLongerDisableable lists commands that older releases let chats disable
// and that have since lost that (helpers.IsDisableable is the live list).
// /enable refuses them, so a stored row could never be cleared: migration
// 20261018130000 deleted the existing ones and backup imports skip them. Add a
// command here, with a migration deleting its rows, whenever it stops being
// disableable.
var noLongerDisableable = []string{"export", "import"}

// IsNoLongerDisableable reports whether cmd was disableable in an older
// release but is not any more.
func IsNoLongerDisableable(cmd string) bool {
	return slices.Contains(noLongerDisableable, strings.ToLower(cmd))
}

func DisableCMD(chatID int64, cmd string) error {
	disableSetting := &models.DisableSettings{
		ChatId:   chatID,
		Command:  cmd,
		Disabled: true,
	}

	err := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}, {Name: "command"}},
		DoNothing: true,
	}).Create(disableSetting).Error
	if err != nil {
		log.Errorf("[Database][DisableCMD]: %v", err)
		return err
	}

	invalidateDisabledCommandsCache(chatID)
	return nil
}

func EnableCMD(chatID int64, cmd string) error {
	err := db.DB.Where("chat_id = ? AND command = ?", chatID, cmd).Delete(&models.DisableSettings{}).Error
	if err != nil {
		log.Errorf("[Database][EnableCMD]: %v", err)
		return err
	}

	invalidateDisabledCommandsCache(chatID)
	return nil
}

func GetChatDisabledCMDs(chatId int64) []string {
	commands, err := getChatDisabledCMDs(chatId)
	if err != nil {
		log.Errorf("[Database] GetChatDisabledCMDs: %v - %d", err, chatId)
		return []string{}
	}
	return commands
}

func getChatDisabledCMDs(chatId int64) ([]string, error) {
	return getChatDisabledCMDsContext(context.Background(), chatId)
}

func getChatDisabledCMDsContext(ctx context.Context, chatId int64) ([]string, error) {
	var disableSettings []*models.DisableSettings
	err := db.GetRecordsContext(ctx, &disableSettings, models.DisableSettings{ChatId: chatId, Disabled: true})
	if err != nil {
		return nil, err
	}

	commands := make([]string, len(disableSettings))
	for i, setting := range disableSettings {
		commands[i] = setting.Command
	}
	return commands, nil
}

func GetChatDisabledCMDsCached(chatId int64) []string {
	return GetChatDisabledCMDsCachedContext(context.Background(), chatId)
}

func GetChatDisabledCMDsCachedContext(ctx context.Context, chatId int64) []string {
	cacheKey := DisabledCommandsProjection.Key(chatId)
	result, err := cache.GetFromCacheOrLoad(ctx, cacheKey, cache.CacheTTLDisabledCmds, func(ctx context.Context) ([]string, error) {
		return getChatDisabledCMDsContext(ctx, chatId)
	})
	if err != nil {
		log.Errorf("[Cache] Failed to get disabled commands from cache for chat %d: %v", chatId, err)
		return nil
	}
	return result
}

func invalidateDisabledCommandsCache(chatID int64) {
	cache.DeleteCache(DisabledCommandsProjection.Key(chatID))
}

// ToggleDel upserts the chat's settings row: two first toggles of a chat
// would each find no row and both insert one.
func ToggleDel(chatId int64, pref bool) error {
	err := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}},
		DoUpdates: clause.Assignments(map[string]any{"delete_commands": pref, "updated_at": time.Now()}),
	}).Create(&models.DisableChatSettings{ChatId: chatId, DeleteCommands: pref}).Error
	if err != nil {
		log.Errorf("[Database] ToggleDel: %v", err)
		return err
	}
	return nil
}

// GetChatSettings reads preferences without creating a row or supplying defaults.
func GetChatSettings(chatId int64) *models.DisableChatSettings {
	var settings models.DisableChatSettings
	if err := db.GetRecord(&settings, models.DisableChatSettings{ChatId: chatId}); err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Errorf("[Database] GetChatSettings: %v", err)
		}
		return nil
	}
	return &settings
}

func ShouldDel(chatId int64) bool {
	settings := GetChatSettings(chatId)
	return settings != nil && settings.DeleteCommands
}

func LoadDisableStats() (disabledCmds, disableEnabledChats int64) {
	err := db.DB.Model(&models.DisableSettings{}).Where("disabled = ?", true).Count(&disabledCmds).Error
	if err != nil {
		log.Errorf("[Database] LoadDisableStats (commands): %v", err)
		return 0, 0
	}

	err = db.DB.Model(&models.DisableSettings{}).Where("disabled = ?", true).Distinct("chat_id").Count(&disableEnabledChats).Error
	if err != nil {
		log.Errorf("[Database] LoadDisableStats (chats): %v", err)
		return disabledCmds, 0
	}

	return
}
