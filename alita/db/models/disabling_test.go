package models

import (
	"reflect"
	"strings"
	"testing"
)

func TestDisableSettingsDoesNotMapChatLevelDeleteSetting(t *testing.T) {
	modelType := reflect.TypeFor[DisableSettings]()
	for field := range modelType.Fields() {
		if strings.Contains(field.Tag.Get("gorm"), "column:delete_commands") {
			t.Fatalf("DisableSettings.%s maps delete_commands; that column belongs to DisableChatSettings", field.Name)
		}
	}
}
