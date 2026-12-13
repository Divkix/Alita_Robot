package antiflood

import (
	"context"
	"errors"
	"time"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

func GetFloodContext(ctx context.Context, chatID int64) (floodSrc *models.AntifloodSettings) {
	floodSrc, err := GetAntifloodSettingsCachedContext(ctx, chatID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.DefaultAntifloodSettings(chatID)
		}
		log.Errorf("[Database][GetFlood]: %v", err)
		return models.DefaultAntifloodSettings(chatID)
	}
	return floodSrc
}

// upsertChatFields writes the supplied columns atomically, creating the row
// when missing. A created row starts with flood_limit 0 (disabled) instead of
// the column default 5, so only SetFloodContext can turn antiflood on. The
// insert goes through a map because GORM replaces a zero struct field with its
// `default` tag on create.
func upsertChatFields(ctx context.Context, chatID int64, fields map[string]any) error {
	columns := make([]string, 0, len(fields)+1)
	for column := range fields {
		columns = append(columns, column)
	}
	columns = append(columns, "updated_at")
	now := time.Now()
	fields["chat_id"] = chatID
	if _, ok := fields["flood_limit"]; !ok {
		fields["flood_limit"] = 0
	}
	fields["created_at"] = now
	fields["updated_at"] = now
	if err := db.DB.WithContext(ctx).Model(&models.AntifloodSettings{}).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}},
		DoUpdates: clause.AssignmentColumns(columns),
	}).Create(fields).Error; err != nil {
		log.Errorf("[Database] upsertChatFields: %v - %d", err, chatID)
		return err
	}
	cache.DeleteCache(SettingsProjection.Key(chatID))
	return nil
}

// SetFloodContext saves the flood limit. Like the other setters, it compares
// with the table, not the cached settings: a write on another replica leaves
// this replica's cached copy stale for up to CACHE_LOCAL_TTL, and a setter
// that matched the stale copy would report a value as saved without writing it.
func SetFloodContext(ctx context.Context, chatID int64, limit int) error {
	floodSrc, err := GetAntifloodSettingsContext(ctx, chatID)
	if err != nil {
		return err
	}

	if floodSrc.Limit == limit {
		return nil
	}

	// Update only flood_limit: writing back the cached action would clobber a
	// concurrent SetFloodModeContext with a stale value.
	return upsertChatFields(ctx, chatID, map[string]any{"flood_limit": limit})
}

func SetFloodModeContext(ctx context.Context, chatID int64, mode string, actionTime int) error {
	if mode != "tban" && mode != "tmute" {
		actionTime = 0
	}
	floodSrc, err := GetAntifloodSettingsContext(ctx, chatID)
	if err != nil {
		return err
	}
	if floodSrc.Action == mode && floodSrc.FloodActionTime == actionTime {
		return nil
	}
	return upsertChatFields(ctx, chatID, map[string]any{"action": mode, "flood_action_time": actionTime})
}

func SetFloodMsgDelContext(ctx context.Context, chatID int64, val bool) error {
	floodSrc, err := GetAntifloodSettingsContext(ctx, chatID)
	if err != nil {
		return err
	}
	if floodSrc.DeleteAntifloodMessage == val {
		return nil
	}
	return upsertChatFields(ctx, chatID, map[string]any{"delete_antiflood_message": val})
}

func LoadAntifloodStats() (antiCount int64) {
	var totalCount int64
	var noAntiCount int64

	err := db.DB.Model(&models.AntifloodSettings{}).Count(&totalCount).Error
	if err != nil {
		log.Errorf("[Database] LoadAntifloodStats: %v", err)
		return 0
	}

	err = db.DB.Model(&models.AntifloodSettings{}).Where("flood_limit = ?", 0).Count(&noAntiCount).Error
	if err != nil {
		log.Errorf("[Database] LoadAntifloodStats: %v", err)
		return 0
	}

	antiCount = totalCount - noAntiCount

	return
}
