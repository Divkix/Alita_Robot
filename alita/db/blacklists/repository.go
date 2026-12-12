package blacklists

import (
	"context"
	"errors"
	"strings"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

// lockChat takes the chats row lock that every write of a chat's words and
// their action holds, so an add copies an action no /blaction is changing. A
// word row references its chats row, so a chat without one has no words.
func lockChat(tx *gorm.DB, chatId int64) error {
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").
		Where("chat_id = ?", chatId).
		Take(&models.Chat{}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	return err
}

// chatBlacklistAction returns the action and duration a new word inherits:
// /blaction writes both into every word row, so they are copied from the oldest
// existing row; a chat without words starts at "warn" with no duration. The
// caller holds lockChat.
func chatBlacklistAction(tx *gorm.DB, chatId int64) (string, int, error) {
	var settings models.BlacklistSettings
	if err := tx.Select("action", "action_time").
		Where("chat_id = ?", chatId).
		Order("id").
		Limit(1).
		Find(&settings).Error; err != nil {
		return "", 0, err
	}
	if settings.Action != "" {
		return settings.Action, settings.ActionTime, nil
	}
	return "warn", 0, nil
}

// AddBlacklist stores a new word with the chat's current action and duration.
func AddBlacklist(chatId int64, trigger string) error {
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockChat(tx, chatId); err != nil {
			return err
		}
		action, actionTime, err := chatBlacklistAction(tx, chatId)
		if err != nil {
			return err
		}
		return tx.Create(&models.BlacklistSettings{
			ChatId:     chatId,
			Word:       strings.ToLower(trigger),
			Action:     action,
			ActionTime: actionTime,
			Reason:     models.DefaultBlacklistReason,
		}).Error
	})
	if err != nil {
		log.Errorf("[Database] AddBlacklist: %v - %d", err, chatId)
		return err
	}

	cache.DeleteCache(BlacklistProjection.Key(chatId))
	return nil
}

// AddBlacklistBulk inserts every trigger the chat does not have yet in one
// statement and invalidates the blacklist cache once. It keeps the single-word
// semantics: words are lower-cased, copy the chat's current action and duration,
// and carry the default reason; words already present are skipped.
func AddBlacklistBulk(chatId int64, triggers []string) error {
	words := make([]string, 0, len(triggers))
	seen := make(map[string]struct{}, len(triggers))
	for _, trigger := range triggers {
		word := strings.ToLower(trigger)
		if _, ok := seen[word]; ok {
			continue
		}
		seen[word] = struct{}{}
		words = append(words, word)
	}
	if len(words) == 0 {
		return nil
	}

	var added int64
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockChat(tx, chatId); err != nil {
			return err
		}
		action, actionTime, err := chatBlacklistAction(tx, chatId)
		if err != nil {
			return err
		}
		rows := make([]models.BlacklistSettings, 0, len(words))
		for _, word := range words {
			rows = append(rows, models.BlacklistSettings{
				ChatId:     chatId,
				Word:       word,
				Action:     action,
				ActionTime: actionTime,
				Reason:     models.DefaultBlacklistReason,
			})
		}
		result := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "chat_id"}, {Name: "word"}},
			DoNothing: true,
		}).Create(&rows)
		added = result.RowsAffected
		return result.Error
	})
	if err != nil {
		log.Errorf("[Database] AddBlacklistBulk: %v - %d", err, chatId)
		return err
	}

	if added > 0 {
		cache.DeleteCache(BlacklistProjection.Key(chatId))
	}
	return nil
}

func RemoveBlacklist(chatId int64, trigger string) error {
	result := db.DB.Where("chat_id = ? AND word = ?", chatId, strings.ToLower(trigger)).Delete(&models.BlacklistSettings{})
	if result.Error != nil {
		log.Errorf("[Database] RemoveBlacklist: %v - %d", result.Error, chatId)
		return result.Error
	}

	if result.RowsAffected > 0 {
		cache.DeleteCache(BlacklistProjection.Key(chatId))
	}
	return nil
}

func RemoveAllBlacklist(chatId int64) error {
	err := db.DB.Where("chat_id = ?", chatId).Delete(&models.BlacklistSettings{}).Error
	if err != nil {
		log.Errorf("[Database] RemoveAllBlacklist: %v - %d", err, chatId)
		return err
	}

	cache.DeleteCache(BlacklistProjection.Key(chatId))
	return nil
}

// ErrNoBlacklistWords means the chat has no words to store an action on.
var ErrNoBlacklistWords = errors.New("chat has no blacklisted words")

// SetBlacklistAction writes the action and duration into every word row of the
// chat. With no rows there is nowhere to keep them, so it returns ErrNoBlacklistWords.
func SetBlacklistAction(chatId int64, action string, actionTime int) error {
	action = strings.ToLower(action)
	if action != "tban" && action != "tmute" {
		actionTime = 0
	}
	var updated int64
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockChat(tx, chatId); err != nil {
			return err
		}
		result := tx.Model(&models.BlacklistSettings{}).Where("chat_id = ?", chatId).
			Updates(map[string]any{"action": action, "action_time": actionTime})
		updated = result.RowsAffected
		return result.Error
	})
	if err != nil {
		log.Errorf("[Database] SetBlacklistAction: %v - %d", err, chatId)
		return err
	}
	if updated == 0 {
		return ErrNoBlacklistWords
	}

	cache.DeleteCache(BlacklistProjection.Key(chatId))
	return nil
}

func GetBlacklistSettings(chatId int64) models.BlacklistSettingsSlice {
	return GetBlacklistSettingsContext(context.Background(), chatId)
}

func GetBlacklistSettingsContext(ctx context.Context, chatId int64) models.BlacklistSettingsSlice {
	cacheKey := BlacklistProjection.Key(chatId)
	result, err := cache.GetFromCacheOrLoad(ctx, cacheKey, cache.CacheTTLBlacklist, func(ctx context.Context) (models.BlacklistSettingsSlice, error) {
		var blacklists []*models.BlacklistSettings
		err := db.GetRecordsContext(ctx, &blacklists, models.BlacklistSettings{ChatId: chatId})
		if err != nil {
			log.Errorf("[Database] GetBlacklistSettings: %v - %d", err, chatId)
			return models.BlacklistSettingsSlice{}, err
		}
		return models.BlacklistSettingsSlice(blacklists), nil
	})
	if err != nil {
		return models.BlacklistSettingsSlice{}
	}
	return result
}

func LoadBlacklistsStats() (blacklistTriggers, blacklistChats int64) {
	err := db.DB.Model(&models.BlacklistSettings{}).Count(&blacklistTriggers).Error
	if err != nil {
		log.Errorf("[Database] LoadBlacklistsStats (triggers): %v", err)
		return 0, 0
	}

	err = db.DB.Model(&models.BlacklistSettings{}).Distinct("chat_id").Count(&blacklistChats).Error
	if err != nil {
		log.Errorf("[Database] LoadBlacklistsStats (chats): %v", err)
		return blacklistTriggers, 0
	}

	return
}
