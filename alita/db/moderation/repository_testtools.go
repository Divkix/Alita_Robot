//go:build testtools

package moderation

import (
	"fmt"
	"time"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

// ListForTarget returns a target's events from since on, newest first.
func ListForTarget(userID int64, since time.Time) ([]models.ModerationEvent, error) {
	var rows []models.ModerationEvent
	err := db.DB.
		Where("target_user_id = ? AND created_at >= ?", userID, since.UTC()).
		Order("created_at DESC, id DESC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("list moderation events for target: %w", err)
	}
	return rows, nil
}
