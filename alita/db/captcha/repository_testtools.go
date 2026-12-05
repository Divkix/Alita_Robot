//go:build testtools

package captcha

import (
	"errors"

	"gorm.io/gorm"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

// CreateCaptchaAttemptPreMessage is CreateCaptchaAttemptPreMessageIfEnabled
// without the enabled check or a kept restriction, so a test can give a
// member a challenge in a chat whose captcha it has not turned on.
func CreateCaptchaAttemptPreMessage(userID, chatID int64, answer string, timeout int) (*models.CaptchaAttempts, error) {
	return createCaptchaAttemptPreMessage(userID, chatID, answer, timeout, false, nil)
}

// DeleteCaptchaAttempt deletes every challenge of userID in chatID and the
// messages stored for them.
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

// GetMutedUser returns the member's scheduled unmute, or nil when there is none.
func GetMutedUser(userID, chatID int64) (*models.CaptchaMutedUsers, error) {
	var user models.CaptchaMutedUsers
	err := db.DB.Where("user_id = ? AND chat_id = ?", userID, chatID).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &user, err
}
