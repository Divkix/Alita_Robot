//go:build testtools

package spamfilter

import (
	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

// Get returns one sample, or gorm.ErrRecordNotFound.
func Get(id int64) (*models.SpamSample, error) {
	sample := &models.SpamSample{}
	if err := db.DB.Where("id = ?", id).Take(sample).Error; err != nil {
		return nil, err
	}
	return sample, nil
}
