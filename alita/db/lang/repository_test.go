package lang

import (
	"context"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/cache"
)

func skipIfNoDb(t *testing.T) {
	if db.DB == nil {
		t.Fatal("test database was not initialized")
	}
}

func TestLanguageCRUD(t *testing.T) {
	skipIfNoDb(t)

	scopes := []struct {
		name    string
		change  func(id int64, lang string) error
		get     func(ctx context.Context, id int64) string
		cleanup func(id int64)
	}{
		{"group", ChangeGroupLanguage, getGroupLanguageContext, func(id int64) {
			_ = db.DB.Where("chat_id = ?", id).Delete(&db.Chat{}).Error
			cache.DeleteCache(cache.CacheKey("chat_lang", id))
			cache.DeleteCache(cache.CacheKey("chat", id))
		}},
		{"user", ChangeUserLanguage, getUserLanguageContext, func(id int64) {
			_ = db.DB.Where("user_id = ?", id).Delete(&db.User{}).Error
			cache.DeleteCache(cache.CacheKey("user_lang", id))
			cache.DeleteCache(cache.CacheKey("user", id))
		}},
	}
	cases := []struct {
		name   string
		writes []string
		want   string
	}{
		{"defaults to en", nil, "en"},
		{"set and get", []string{"es"}, "es"},
		{"overwrite", []string{"en", "hi"}, "hi"},
	}
	for _, scope := range scopes {
		for _, tc := range cases {
			t.Run(scope.name+" "+tc.name, func(t *testing.T) {
				id := time.Now().UnixNano()
				t.Cleanup(func() { scope.cleanup(id) })

				for _, lang := range tc.writes {
					if err := scope.change(id, lang); err != nil {
						t.Fatalf("change language to %q error = %v", lang, err)
					}
				}
				if got := scope.get(t.Context(), id); got != tc.want {
					t.Fatalf("language = %q, want %q", got, tc.want)
				}
			})
		}
	}
}

func TestGetLanguageFromPrivateAndGroupContexts(t *testing.T) {
	skipIfNoDb(t)

	base := time.Now().UnixNano()
	userID := base + 901001
	groupID := -1000000000000 - (base % 1000000)
	privateChatID := userID + 1

	t.Cleanup(func() {
		if err := db.DB.Where("user_id = ?", userID).Delete(&db.User{}).Error; err != nil {
			t.Fatalf("cleanup user language: %v", err)
		}
		cache.DeleteCache(cache.CacheKey("user_lang", userID))
		if err := db.DB.Where("chat_id = ?", groupID).Delete(&db.Chat{}).Error; err != nil {
			t.Fatalf("cleanup group language: %v", err)
		}
		cache.DeleteCache(cache.CacheKey("chat_lang", groupID))
	})

	if got := GetLanguage(nil); got != "en" {
		t.Fatalf("GetLanguage(nil) = %q, want en", got)
	}
	if got := GetLanguage(&ext.Context{}); got != "en" {
		t.Fatalf("GetLanguage(empty context) = %q, want en", got)
	}

	if err := ChangeUserLanguage(userID, "es"); err != nil {
		t.Fatalf("ChangeUserLanguage() error = %v", err)
	}
	privateCtx := ext.NewContext(
		&gotgbot.Bot{User: gotgbot.User{Id: 999, IsBot: true}},
		&gotgbot.Update{
			Message: &gotgbot.Message{
				Chat: gotgbot.Chat{Id: userID, Type: "private", FirstName: "Tester"},
				From: &gotgbot.User{Id: userID, FirstName: "Tester"},
			},
		},
		nil,
	)
	if got := GetLanguage(privateCtx); got != "es" {
		t.Fatalf("GetLanguage(private) = %q, want es", got)
	}

	noSenderCtx := ext.NewContext(
		&gotgbot.Bot{User: gotgbot.User{Id: 999, IsBot: true}},
		&gotgbot.Update{Message: &gotgbot.Message{
			Chat: gotgbot.Chat{Id: privateChatID, Type: "private", FirstName: "No Sender"},
		}},
		nil,
	)
	if got := GetLanguage(noSenderCtx); got != "en" {
		t.Fatalf("GetLanguage(private without sender) = %q, want en", got)
	}

	if err := ChangeGroupLanguage(groupID, "fr"); err != nil {
		t.Fatalf("ChangeGroupLanguage() error = %v", err)
	}
	groupCtx := ext.NewContext(
		&gotgbot.Bot{User: gotgbot.User{Id: 999, IsBot: true}},
		&gotgbot.Update{Message: &gotgbot.Message{
			Chat: gotgbot.Chat{Id: groupID, Type: "supergroup", Title: "Lang Group"},
			From: &gotgbot.User{Id: userID, FirstName: "Tester"},
		}},
		nil,
	)
	if got := GetLanguage(groupCtx); got != "fr" {
		t.Fatalf("GetLanguage(group) = %q, want fr", got)
	}
}
