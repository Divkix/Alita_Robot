package captcha

import (
	"context"
	"errors"
	"fmt"
	"time"

	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

var (
	ErrInvalidCaptchaMode   = errors.New("INVALID_CAPTCHA_MODE")
	ErrInvalidTimeout       = errors.New("INVALID_TIMEOUT_RANGE")
	ErrInvalidFailureAction = errors.New("INVALID_FAILURE_ACTION")
	ErrInvalidMaxAttempts   = errors.New("INVALID_MAX_ATTEMPTS")
	ErrNoActiveCaptcha      = errors.New("NO_ACTIVE_CAPTCHA")
	ErrCaptchaDisabled      = errors.New("CAPTCHA_DISABLED")
)

func GetCaptchaSettings(chatID int64) (*models.CaptchaSettings, error) {
	return GetCaptchaSettingsContext(context.Background(), chatID)
}

func GetCaptchaSettingsContext(ctx context.Context, chatID int64) (*models.CaptchaSettings, error) {
	return cache.GetFromCacheOrLoad(ctx, SettingsProjection.Key(chatID), cache.CacheTTLCaptchaSettings, func(ctx context.Context) (*models.CaptchaSettings, error) {
		settings := &models.CaptchaSettings{}
		err := db.GetRecordContext(ctx, settings, map[string]any{"chat_id": chatID})

		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.DefaultCaptchaSettings(chatID), nil
		}

		if err != nil {
			log.Errorf("[Database][GetCaptchaSettings]: %v", err)
			return nil, err
		}

		return settings, nil
	})
}

// Every setter below ensures the chats row that fk_captcha_settings_chat needs
// in one write, using the caller's title to enrich missing or empty chat names.
// Captcha can be configured before anything else has stored the chat: the enable
// button the bot posts on joining a group is often the first admin action.

func SetCaptchaEnabled(chatID int64, chatName string, enabled bool) error {
	updates := map[string]any{
		"chat_id": chatID,
		"enabled": enabled,
	}

	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	err := db.DB.Where("chat_id = ?", chatID).Assign(updates).FirstOrCreate(&models.CaptchaSettings{}).Error
	if err != nil {
		log.Errorf("[Database][SetCaptchaEnabled]: %v", err)
		return err
	}

	cache.DeleteCache(SettingsProjection.Key(chatID))

	return nil
}

// SetCaptchaJoinRequests configures PM verification independently of member captcha.
func SetCaptchaJoinRequests(chatID int64, chatName string, enabled bool) error {
	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	defer cache.DeleteCache(SettingsProjection.Key(chatID))
	if err := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}},
		DoNothing: true,
	}).Create(&models.CaptchaSettings{ChatID: chatID}).Error; err != nil {
		return err
	}
	return db.UpdateRecordWithZeroValues(
		&models.CaptchaSettings{},
		map[string]any{"chat_id": chatID},
		map[string]any{"join_requests": enabled},
	)
}

func SetCaptchaMode(chatID int64, chatName, mode string) error {
	if mode != "math" && mode != "text" {
		return ErrInvalidCaptchaMode
	}

	updates := map[string]any{
		"chat_id":      chatID,
		"captcha_mode": mode,
	}

	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	err := db.DB.Where("chat_id = ?", chatID).Assign(updates).FirstOrCreate(&models.CaptchaSettings{}).Error
	if err != nil {
		log.Errorf("[Database][SetCaptchaMode]: %v", err)
		return err
	}

	cache.DeleteCache(SettingsProjection.Key(chatID))

	return nil
}

func SetCaptchaTimeout(chatID int64, chatName string, timeout int) error {
	if timeout < 1 || timeout > 10 {
		return ErrInvalidTimeout
	}

	updates := map[string]any{
		"chat_id": chatID,
		"timeout": timeout,
	}

	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	err := db.DB.Where("chat_id = ?", chatID).Assign(updates).FirstOrCreate(&models.CaptchaSettings{}).Error
	if err != nil {
		log.Errorf("[Database][SetCaptchaTimeout]: %v", err)
		return err
	}

	cache.DeleteCache(SettingsProjection.Key(chatID))

	return nil
}

func SetCaptchaMaxAttempts(chatID int64, chatName string, maxAttempts int) error {
	if maxAttempts < 1 || maxAttempts > 3 {
		return ErrInvalidMaxAttempts
	}

	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	err := db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "chat_id"}},
		DoUpdates: clause.Assignments(map[string]any{"max_attempts": maxAttempts}),
	}).Create(&models.CaptchaSettings{ChatID: chatID, MaxAttempts: maxAttempts}).Error
	if err != nil {
		log.Errorf("[Database][SetCaptchaMaxAttempts]: %v", err)
		return err
	}

	cache.DeleteCache(SettingsProjection.Key(chatID))
	return nil
}

func SetCaptchaFailureAction(chatID int64, chatName, action string) error {
	if action != "kick" && action != "ban" && action != "mute" {
		return ErrInvalidFailureAction
	}

	updates := map[string]any{
		"chat_id":        chatID,
		"failure_action": action,
	}

	if err := chats.EnsureChatInDb(chatID, chatName); err != nil {
		return err
	}
	err := db.DB.Where("chat_id = ?", chatID).Assign(updates).FirstOrCreate(&models.CaptchaSettings{}).Error
	if err != nil {
		log.Errorf("[Database][SetCaptchaFailureAction]: %v", err)
		return err
	}

	cache.DeleteCache(SettingsProjection.Key(chatID))

	return nil
}

func CreateCaptchaAttemptPreMessage(userID, chatID int64, answer string, timeout int) (*models.CaptchaAttempts, error) {
	return createCaptchaAttemptPreMessage(userID, chatID, answer, timeout, false, nil)
}

// CreateCaptchaAttemptPreMessageIfEnabled creates userID's challenge in chatID
// when captcha is on there, replacing their older challenge and scheduled
// unmutes. When the member has no captcha hold (no challenge, no scheduled
// unmute), any restriction they have is not the captcha's: keep, if not nil,
// is called under the member lock to read it, and what it returns (nil for
// none) is the restriction the new hold restores when it ends.
func CreateCaptchaAttemptPreMessageIfEnabled(userID, chatID int64, answer string, timeout int, keep func() *models.CaptchaKeptRestrictions) (*models.CaptchaAttempts, error) {
	return createCaptchaAttemptPreMessage(userID, chatID, answer, timeout, true, keep)
}

func createCaptchaAttemptPreMessage(userID, chatID int64, answer string, timeout int, requireEnabled bool, keep func() *models.CaptchaKeptRestrictions) (*models.CaptchaAttempts, error) {
	attempt := &models.CaptchaAttempts{
		UserID:       userID,
		ChatID:       chatID,
		Answer:       answer,
		Attempts:     0,
		MessageID:    0,
		RefreshCount: 0,
		ExpiresAt:    time.Now().Add(time.Duration(timeout) * time.Minute),
	}

	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockMember(tx, userID, chatID); err != nil {
			return err
		}
		if requireEnabled {
			var settings models.CaptchaSettings
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("chat_id = ?", chatID).
				First(&settings).Error
			if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !settings.Enabled) {
				return ErrCaptchaDisabled
			}
			if err != nil {
				return err
			}
		}

		var previous models.CaptchaAttempts
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND chat_id = ?", userID, chatID).
			Order("id DESC").
			First(&previous).Error
		held := err == nil
		if held {
			attempt.PreviousMessageID = previous.MessageID
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if !held {
			var scheduled int64
			if err := tx.Model(&models.CaptchaMutedUsers{}).
				Where("user_id = ? AND chat_id = ?", userID, chatID).Count(&scheduled).Error; err != nil {
				return err
			}
			held = scheduled > 0
		}
		// Under an older hold the member's restriction is the captcha's, and
		// the restriction kept for that hold carries over to this one.
		if !held {
			var kept *models.CaptchaKeptRestrictions
			if keep != nil {
				kept = keep()
			}
			if err := setKeptRestriction(tx, userID, chatID, kept); err != nil {
				return err
			}
		}

		// Remove dependent messages explicitly as well as relying on the
		// production foreign-key cascade; SQLite test schemas may not enforce it.
		if err := tx.Where("user_id = ? AND chat_id = ?", userID, chatID).
			Delete(&models.StoredMessages{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ? AND chat_id = ?", userID, chatID).Delete(&models.CaptchaAttempts{}).Error; err != nil {
			return err
		}
		// The new challenge supersedes every older hold, such as a 24-hour
		// failure mute from before a leave: its ending lifts the mute.
		if err := tx.Where("user_id = ? AND chat_id = ?", userID, chatID).Delete(&models.CaptchaMutedUsers{}).Error; err != nil {
			return err
		}

		if err := tx.Create(attempt).Error; err != nil {
			return err
		}
		return nil
	})

	if err != nil {
		log.Errorf("[Database][CreateCaptchaAttemptPreMessage]: %v", err)
		return nil, err
	}
	// Invalidate only after commit: inside the transaction a concurrent reader
	// could reload "no pending attempt" before the insert is visible and cache it.
	cache.DeleteCache(captchaPendingCacheKey(chatID))
	return attempt, nil
}

const captchaPendingCacheTTL = 2 * time.Minute

func captchaPendingCacheKey(chatID int64) string {
	return PendingProjection.Key(chatID)
}

// HasPendingCaptchaAttemptsContext reports whether the chat has any unexpired
// captcha attempt. A stale true is harmless (callers fall through to the
// per-user query); a false is invalidated by every attempt creation.
// The per-chat flag is alita:cache:captcha_pending:<chat>. Any code inserting into
// captcha_attempts must DeleteCache that key after commit, not inside the transaction.
func HasPendingCaptchaAttemptsContext(ctx context.Context, chatID int64) (bool, error) {
	return cache.GetFromCacheOrLoad(ctx, captchaPendingCacheKey(chatID), captchaPendingCacheTTL, func(ctx context.Context) (bool, error) {
		var ids []uint
		err := db.DB.WithContext(ctx).Model(&models.CaptchaAttempts{}).
			Where("chat_id = ? AND expires_at > ?", chatID, time.Now()).
			Limit(1).Pluck("id", &ids).Error
		if err != nil {
			log.Errorf("[Database][HasPendingCaptchaAttempts]: %v", err)
			return false, err
		}
		return len(ids) > 0, nil
	})
}

func UpdateCaptchaAttemptMessageID(attemptID uint, messageID int64) error {
	result := db.DB.Model(&models.CaptchaAttempts{}).Where("id = ?", attemptID).Update("message_id", messageID)
	if result.Error != nil {
		log.Errorf("[Database][UpdateCaptchaAttemptMessageID]: %v", result.Error)
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNoActiveCaptcha
	}
	return nil
}

func GetCaptchaAttempt(userID, chatID int64) (*models.CaptchaAttempts, error) {
	attempt := &models.CaptchaAttempts{}
	err := db.DB.Where("user_id = ? AND chat_id = ? AND expires_at > ?",
		userID, chatID, time.Now()).First(attempt).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}

	if err != nil {
		log.Errorf("[Database][GetCaptchaAttempt]: %v", err)
		return nil, err
	}

	return attempt, nil
}

func GetCaptchaAttemptIncludingExpired(userID, chatID int64) (*models.CaptchaAttempts, error) {
	attempt := &models.CaptchaAttempts{}
	err := db.DB.Where("user_id = ? AND chat_id = ?", userID, chatID).
		Order("id DESC").
		First(attempt).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		log.Errorf("[Database][GetCaptchaAttemptIncludingExpired]: %v", err)
		return nil, err
	}
	return attempt, nil
}

func GetCaptchaAttemptByID(attemptID uint) (*models.CaptchaAttempts, error) {
	attempt := &models.CaptchaAttempts{}
	err := db.DB.First(attempt, attemptID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		log.Errorf("[Database][GetCaptchaAttemptByID]: %v", err)
		return nil, err
	}
	return attempt, nil
}

func IncrementCaptchaAttempts(
	attemptID uint,
	userID, chatID int64,
	expectedAnswer string,
	expectedMessageID int64,
	expectedRefreshCount int,
) (*models.CaptchaAttempts, error) {
	result := db.DB.Model(&models.CaptchaAttempts{}).
		Where(
			"id = ? AND user_id = ? AND chat_id = ? AND answer = ? AND message_id = ? AND refresh_count = ? AND expires_at > ?",
			attemptID,
			userID,
			chatID,
			expectedAnswer,
			expectedMessageID,
			expectedRefreshCount,
			time.Now(),
		).
		Update("attempts", gorm.Expr("attempts + 1"))
	if result.Error != nil {
		log.Errorf("[Database][IncrementCaptchaAttempts]: %v", result.Error)
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrNoActiveCaptcha
	}

	attempt := &models.CaptchaAttempts{}
	if err := db.DB.First(attempt, attemptID).Error; err != nil {
		log.Errorf("[Database][IncrementCaptchaAttempts:Reload]: %v", err)
		return nil, err
	}
	return attempt, nil
}

func DeleteCaptchaAttempt(userID, chatID int64) error {
	return db.DB.Transaction(func(tx *gorm.DB) error {
		var ids []uint
		if err := tx.Model(&models.CaptchaAttempts{}).
			Where("user_id = ? AND chat_id = ?", userID, chatID).
			Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := tx.Where("id IN ?", ids).Delete(&models.CaptchaAttempts{}).Error; err != nil {
			return err
		}
		return tx.Where("attempt_id IN ?", ids).Delete(&models.StoredMessages{}).Error
	})
}

func DeleteCaptchaAttemptByIDAtomic(attemptID uint, userID, chatID int64) (bool, error) {
	deleted, err := deleteCaptchaAttemptAtomic(
		attemptID,
		false,
		0,
		0,
		"id = ? AND user_id = ? AND chat_id = ?",
		attemptID,
		userID,
		chatID,
	)
	if err != nil {
		log.Errorf("[Database][DeleteCaptchaAttemptByIDAtomic]: %v", err)
	}
	return deleted, err
}

func CompleteCaptchaAttemptAtomic(
	attemptID uint,
	userID, chatID int64,
	answer string,
	expectedMessageID int64,
	expectedRefreshCount int,
) (bool, error) {
	deleted, err := deleteCaptchaAttemptAtomic(
		attemptID,
		true,
		userID,
		chatID,
		"id = ? AND user_id = ? AND chat_id = ? AND answer = ? AND message_id = ? AND refresh_count = ? AND expires_at > ?",
		attemptID,
		userID,
		chatID,
		answer,
		expectedMessageID,
		expectedRefreshCount,
		time.Now(),
	)
	if err != nil {
		log.Errorf("[Database][CompleteCaptchaAttemptAtomic]: %v", err)
	}
	return deleted, err
}

func ReleaseCaptchaAttemptAtomic(attemptID uint, userID, chatID int64) (bool, error) {
	deleted, err := deleteCaptchaAttemptAtomic(
		attemptID,
		true,
		userID,
		chatID,
		"id = ? AND user_id = ? AND chat_id = ?",
		attemptID,
		userID,
		chatID,
	)
	if err != nil {
		log.Errorf("[Database][ReleaseCaptchaAttemptAtomic]: %v", err)
	}
	return deleted, err
}

func deleteCaptchaAttemptAtomic(
	attemptID uint,
	scheduleUnmute bool,
	userID, chatID int64,
	where string,
	args ...any,
) (bool, error) {
	var deleted bool
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Where(where, args...).Delete(&models.CaptchaAttempts{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		deleted = true
		if err := tx.Where("attempt_id = ?", attemptID).Delete(&models.StoredMessages{}).Error; err != nil {
			return err
		}
		if scheduleUnmute {
			return createMutedUser(tx, userID, chatID, time.Now().UTC())
		}
		return nil
	})
	if err != nil {
		deleted = false
	}
	return deleted, err
}

func DeleteAllCaptchaAttempts(chatID int64) error {
	return db.DB.Transaction(func(tx *gorm.DB) error {
		var ids []uint
		if err := tx.Model(&models.CaptchaAttempts{}).Where("chat_id = ?", chatID).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := tx.Where("id IN ?", ids).Delete(&models.CaptchaAttempts{}).Error; err != nil {
			return err
		}
		return tx.Where("attempt_id IN ?", ids).Delete(&models.StoredMessages{}).Error
	})
}

func UpdateCaptchaAttemptOnRefreshByID(
	attemptID uint,
	expectedAnswer string,
	expectedMessageID int64,
	expectedRefreshCount int,
	newAnswer string,
	newMessageID int64,
) (*models.CaptchaAttempts, error) {
	updates := map[string]any{
		"answer":        newAnswer,
		"message_id":    newMessageID,
		"refresh_count": gorm.Expr("COALESCE(refresh_count, 0) + 1"),
	}
	result := db.DB.Model(&models.CaptchaAttempts{}).
		Where(
			"id = ? AND answer = ? AND message_id = ? AND refresh_count = ? AND expires_at > ?",
			attemptID,
			expectedAnswer,
			expectedMessageID,
			expectedRefreshCount,
			time.Now(),
		).
		Updates(updates)
	if result.Error != nil {
		log.Errorf("[Database][UpdateCaptchaAttemptOnRefreshByID:Update]: %v", result.Error)
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}

	attempt := &models.CaptchaAttempts{}
	err := db.DB.First(attempt, attemptID).Error
	if err != nil {
		log.Errorf("[Database][UpdateCaptchaAttemptOnRefreshByID:Reload]: %v", err)
		return nil, err
	}
	return attempt, nil
}

// AdvanceCaptchaAttemptStage replaces a passed round's question with the next
// one. The observed answer, message, refresh count and stage fence duplicate
// callbacks from every round; nil means the challenge expired, advanced or was
// replaced. Attempts carry over, so the budget spans all rounds.
func AdvanceCaptchaAttemptStage(
	attemptID uint,
	expectedAnswer string,
	expectedMessageID int64,
	expectedRefreshCount, expectedStage int,
	newAnswer string,
	newMessageID int64,
) (*models.CaptchaAttempts, error) {
	result := db.DB.Model(&models.CaptchaAttempts{}).
		Where(
			"id = ? AND answer = ? AND message_id = ? AND refresh_count = ? AND stage = ? AND expires_at > ?",
			attemptID,
			expectedAnswer,
			expectedMessageID,
			expectedRefreshCount,
			expectedStage,
			time.Now(),
		).
		Updates(map[string]any{
			"stage":      gorm.Expr("stage + 1"),
			"answer":     newAnswer,
			"message_id": newMessageID,
		})
	if result.Error != nil {
		log.Errorf("[Database][AdvanceCaptchaAttemptStage:Update]: %v", result.Error)
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}

	attempt := &models.CaptchaAttempts{}
	if err := db.DB.First(attempt, attemptID).Error; err != nil {
		log.Errorf("[Database][AdvanceCaptchaAttemptStage:Reload]: %v", err)
		return nil, err
	}
	return attempt, nil
}

func StoreMessageForCaptcha(userID, chatID int64, attemptID uint, messageType int, content, fileID, caption string) error {
	storedMsg := &models.StoredMessages{
		UserID:      userID,
		ChatID:      chatID,
		AttemptID:   attemptID,
		MessageType: messageType,
		Content:     content,
		FileID:      fileID,
		Caption:     caption,
	}

	err := db.DB.Create(storedMsg).Error
	if err != nil {
		log.Errorf("[Database][StoreMessageForCaptcha]: %v", err)
		return err
	}

	return nil
}

func GetStoredMessagesForAttempt(attemptID uint) ([]*models.StoredMessages, error) {
	var messages []*models.StoredMessages
	err := db.DB.Where("attempt_id = ?", attemptID).Order("created_at ASC").Find(&messages).Error
	if err != nil {
		log.Errorf("[Database][GetStoredMessagesForAttempt]: %v", err)
		return nil, err
	}
	return messages, nil
}

func GetStoredMessagesForUser(userID, chatID int64) ([]*models.StoredMessages, error) {
	var messages []*models.StoredMessages
	err := db.DB.Where("user_id = ? AND chat_id = ?", userID, chatID).Order("created_at ASC").Find(&messages).Error
	if err != nil {
		log.Errorf("[Database][GetStoredMessagesForUser]: %v", err)
		return nil, err
	}
	return messages, nil
}

func DeleteStoredMessagesForAttempt(attemptID uint) error {
	result := db.DB.Where("attempt_id = ?", attemptID).Delete(&models.StoredMessages{})
	if result.Error != nil {
		log.Errorf("[Database][DeleteStoredMessagesForAttempt]: %v", result.Error)
		return result.Error
	}

	if result.RowsAffected > 0 {
		log.Debugf("[Database][DeleteStoredMessagesForAttempt]: Deleted %d stored messages for attempt %d", result.RowsAffected, attemptID)
	}

	return nil
}

func DeleteStoredMessagesForUser(userID, chatID int64) error {
	result := db.DB.Where("user_id = ? AND chat_id = ?", userID, chatID).Delete(&models.StoredMessages{})
	if result.Error != nil {
		log.Errorf("[Database][DeleteStoredMessagesForUser]: %v", result.Error)
		return result.Error
	}

	if result.RowsAffected > 0 {
		log.Debugf("[Database][DeleteStoredMessagesForUser]: Deleted %d stored messages for user %d in chat %d", result.RowsAffected, userID, chatID)
	}

	return nil
}

func CountStoredMessagesForAttempt(attemptID uint) (int64, error) {
	var count int64
	err := db.DB.Model(&models.StoredMessages{}).Where("attempt_id = ?", attemptID).Count(&count).Error
	if err != nil {
		log.Errorf("[Database][CountStoredMessagesForAttempt]: %v", err)
		return 0, err
	}
	return count, nil
}

func GetExpiredCaptchaAttempts() ([]*models.CaptchaAttempts, error) {
	var attempts []*models.CaptchaAttempts
	err := db.DB.Where("expires_at < ?", time.Now()).Find(&attempts).Error
	if err != nil {
		log.Errorf("[Database][GetExpiredCaptchaAttempts]: %v", err)
		return nil, err
	}
	return attempts, nil
}

func GetAllPendingCaptchaAttempts() ([]*models.CaptchaAttempts, error) {
	var attempts []*models.CaptchaAttempts
	err := db.DB.Find(&attempts).Error
	if err != nil {
		log.Errorf("[Database][GetAllPendingCaptchaAttempts]: %v", err)
		return nil, err
	}
	return attempts, nil
}

func GetCaptchaAttemptsForChat(chatID int64) ([]*models.CaptchaAttempts, error) {
	var attempts []*models.CaptchaAttempts
	if err := db.DB.Where("chat_id = ?", chatID).Find(&attempts).Error; err != nil {
		log.Errorf("[Database][GetCaptchaAttemptsForChat]: %v", err)
		return nil, err
	}
	return attempts, nil
}

func DeleteCaptchaAttemptsByIDs(ids []uint) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("id IN ?", ids).Delete(&models.CaptchaAttempts{})
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected
		return tx.Where("attempt_id IN ?", ids).Delete(&models.StoredMessages{}).Error
	})
	if err != nil {
		log.Errorf("[Database][DeleteCaptchaAttemptsByIDs]: %v", err)
		return 0, err
	}
	return deleted, nil
}

func CreateMutedUser(userID, chatID int64, unmuteAt time.Time) error {
	return createMutedUser(db.DB, userID, chatID, unmuteAt)
}

func createMutedUser(database *gorm.DB, userID, chatID int64, unmuteAt time.Time) error {
	mutedUser := &models.CaptchaMutedUsers{
		UserID:   userID,
		ChatID:   chatID,
		UnmuteAt: unmuteAt,
	}
	return database.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "chat_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"unmute_at"}),
	}).Create(mutedUser).Error
}

// lockMember takes the member lock of userID in chatID for the rest of tx. On
// PostgreSQL it is a transaction-scoped advisory lock; SQLite serialises
// writers already and has no equivalent.
func lockMember(tx *gorm.DB, userID, chatID int64) error {
	if tx.Name() != "postgres" {
		return nil
	}
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", fmt.Sprintf("%d:%d", chatID, userID)).Error
}

// MemberLock is a member's captcha state while their member lock is held. A
// mute or unmute decided from that state is applied inside WithMemberLock, so
// it reaches Telegram before any other locked decision for the member: a new
// attempt, the challenge's mute and the 24-hour failure mute take the lock
// too. formal/captcha model-checks the protocol.
type MemberLock struct {
	tx             *gorm.DB
	userID, chatID int64
}

// WithMemberLock runs fn under the member lock of userID in chatID and
// commits what fn wrote even when fn returns an error, which it returns.
// fn must do its database work through the MemberLock: with one pooled
// connection, any other query would wait on the lock's transaction forever.
func WithMemberLock(userID, chatID int64, fn func(MemberLock) error) error {
	var fnErr error
	err := db.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockMember(tx, userID, chatID); err != nil {
			return err
		}
		fnErr = fn(MemberLock{tx: tx, userID: userID, chatID: chatID})
		return nil
	})
	if err != nil {
		return errors.Join(err, fnErr)
	}
	return fnErr
}

// HoldOwed reports whether the member must stay muted: a challenge is
// pending (expired or not, until an ending claims it), or a 24-hour failure
// mute is not due yet.
func (m MemberLock) HoldOwed() (bool, error) {
	var attempts int64
	if err := m.tx.Model(&models.CaptchaAttempts{}).
		Where("user_id = ? AND chat_id = ?", m.userID, m.chatID).Count(&attempts).Error; err != nil {
		return false, err
	}
	if attempts > 0 {
		return true, nil
	}
	var holds int64
	err := m.tx.Model(&models.CaptchaMutedUsers{}).
		Where("user_id = ? AND chat_id = ? AND unmute_at > ?", m.userID, m.chatID, time.Now()).Count(&holds).Error
	return holds > 0, err
}

// AttemptPending reports whether the member's attempt attemptID still
// exists, so no ending has claimed it.
func (m MemberLock) AttemptPending(attemptID uint) (bool, error) {
	var n int64
	err := m.tx.Model(&models.CaptchaAttempts{}).
		Where("id = ? AND user_id = ? AND chat_id = ?", attemptID, m.userID, m.chatID).Count(&n).Error
	return n > 0, err
}

// Held reports whether the member has a captcha hold: a pending attempt or a
// scheduled unmute. Without one, a restriction is not the captcha's.
func (m MemberLock) Held() (bool, error) {
	var attempts int64
	if err := m.tx.Model(&models.CaptchaAttempts{}).
		Where("user_id = ? AND chat_id = ?", m.userID, m.chatID).Count(&attempts).Error; err != nil {
		return false, err
	}
	if attempts > 0 {
		return true, nil
	}
	return m.Scheduled()
}

// Scheduled reports whether the member has a scheduled unmute. Every
// captcha mute has a pending attempt or a scheduled unmute until it is lifted.
func (m MemberLock) Scheduled() (bool, error) {
	var n int64
	err := m.tx.Model(&models.CaptchaMutedUsers{}).
		Where("user_id = ? AND chat_id = ?", m.userID, m.chatID).Count(&n).Error
	return n > 0, err
}

// KeptRestriction returns the restriction the member's hold restores, or nil.
func (m MemberLock) KeptRestriction() (*models.CaptchaKeptRestrictions, error) {
	var kept models.CaptchaKeptRestrictions
	err := m.tx.Where("user_id = ? AND chat_id = ?", m.userID, m.chatID).First(&kept).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &kept, err
}

// Keep makes kept the restriction the member's hold restores; nil drops it.
func (m MemberLock) Keep(kept *models.CaptchaKeptRestrictions) error {
	return setKeptRestriction(m.tx, m.userID, m.chatID, kept)
}

// ScheduleUnmute sets the member's scheduled unmute to unmuteAt.
func (m MemberLock) ScheduleUnmute(unmuteAt time.Time) error {
	return createMutedUser(m.tx, m.userID, m.chatID, unmuteAt)
}

// EndHold deletes the member's scheduled unmute and kept restriction.
func (m MemberLock) EndHold() error {
	return endHold(m.tx, m.userID, m.chatID)
}

func endHold(tx *gorm.DB, userID, chatID int64) error {
	if err := tx.Where("user_id = ? AND chat_id = ?", userID, chatID).Delete(&models.CaptchaMutedUsers{}).Error; err != nil {
		return err
	}
	return setKeptRestriction(tx, userID, chatID, nil)
}

// setKeptRestriction makes kept the member's kept restriction; nil deletes it.
func setKeptRestriction(tx *gorm.DB, userID, chatID int64, kept *models.CaptchaKeptRestrictions) error {
	if kept == nil {
		return tx.Where("user_id = ? AND chat_id = ?", userID, chatID).Delete(&models.CaptchaKeptRestrictions{}).Error
	}
	row := *kept
	row.ID, row.UserID, row.ChatID = 0, userID, chatID
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "chat_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"permissions", "until_date"}),
	}).Create(&row).Error
}

func GetUsersToUnmute() ([]*models.CaptchaMutedUsers, error) {
	var users []*models.CaptchaMutedUsers
	err := db.DB.Where("unmute_at < ?", time.Now()).Find(&users).Error
	return users, err
}

func GetMutedUsersForChat(chatID int64) ([]*models.CaptchaMutedUsers, error) {
	var users []*models.CaptchaMutedUsers
	err := db.DB.Where("chat_id = ?", chatID).Find(&users).Error
	return users, err
}

func GetMutedUser(userID, chatID int64) (*models.CaptchaMutedUsers, error) {
	var user models.CaptchaMutedUsers
	err := db.DB.Where("user_id = ? AND chat_id = ?", userID, chatID).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &user, err
}

// DeleteMutedUser ends the member's captcha hold without a lift: it deletes
// their scheduled unmute and kept restriction, for an ending that leaves
// nothing to restore (gone, kicked or banned).
func DeleteMutedUser(userID, chatID int64) error {
	return db.DB.Transaction(func(tx *gorm.DB) error { return endHold(tx, userID, chatID) })
}

func DeleteMutedUsersByIDs(ids []uint) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result := db.DB.Delete(&models.CaptchaMutedUsers{}, ids)
	return result.RowsAffected, result.Error
}

func LoadCaptchaStats() (enabledChats, pendingAttempts, mutedUsers int64) {
	enabledChats = db.CountRows(&models.CaptchaSettings{}, "enabled = ?", true)
	pendingAttempts = db.CountRows(&models.CaptchaAttempts{}, "expires_at > ?", time.Now())
	mutedUsers = db.CountRows(&models.CaptchaMutedUsers{}, "unmute_at > ?", time.Now())
	return
}
