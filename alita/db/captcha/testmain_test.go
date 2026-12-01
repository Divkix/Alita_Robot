package captcha

import (
	"os"
	"testing"

	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/internal/testdb"
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Run(m,
		&models.CaptchaSettings{},
		&models.CaptchaAttempts{},
		&models.JoinRequestCaptcha{},
		&models.StoredMessages{},
		&models.CaptchaMutedUsers{},
		&models.CaptchaKeptRestrictions{},
	))
}
