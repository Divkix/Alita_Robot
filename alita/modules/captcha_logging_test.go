//go:build testtools

package modules

import (
	"net/http"
	"strings"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	log "github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"

	"github.com/divkix/Alita_Robot/alita/db"
	dbcache "github.com/divkix/Alita_Robot/alita/db/cache"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/greetings"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
	alitaerrors "github.com/divkix/Alita_Robot/alita/utils/errors"
)

func TestReportCaptchaFailureLogLevel(t *testing.T) {
	useRealLocales(t)
	chatID := uniqueModuleChatID()
	langKey := chats.ChatLangProjection.Key(chatID)
	if err := cache.GetMarshal().Set(t.Context(), langKey, "en"); err != nil {
		t.Fatalf("cache chat language: %v", err)
	}
	t.Cleanup(func() { dbcache.DeleteCache(langKey) })

	rateLimit := &gotgbot.TelegramError{
		Method:      "sendMessage",
		Code:        http.StatusTooManyRequests,
		Description: "Too Many Requests: retry after 27",
	}
	for _, tt := range []struct {
		name string
		err  error
		want log.Level
	}{
		{name: "Telegram_429", err: rateLimit, want: log.WarnLevel},
		{name: "wrapped_Telegram_429", err: alitaerrors.Wrapf(rateLimit, "send to chat %d", chatID), want: log.WarnLevel},
		{name: "Telegram_500", err: &gotgbot.TelegramError{
			Method: "sendMessage", Code: http.StatusInternalServerError, Description: "Internal Server Error",
		}, want: log.ErrorLevel},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			client.errors["sendMessage"] = tt.err
			hook := captureCaptchaLogs(t)

			reportCaptchaFailure(newModuleTestBot(client), chatID, 42, "Member", "kick", 0)

			client.onlyCall(t, "sendMessage")
			assertCaptchaLogLevel(t, hook, "Failed to send captcha failure message", tt.want)
		})
	}
}

func TestCaptchaVerifyWelcomeSendLogLevel(t *testing.T) {
	useRealLocales(t)
	chatID := uniqueModuleChatID()
	attempt := finalRoundCaptchaAttempt(t, chatID, 123)
	if err := greetings.SetWelcomeText(chatID, "Welcome {first}", "", nil, db.TEXT); err != nil {
		t.Fatalf("SetWelcomeText() error = %v", err)
	}
	client := newModuleBotClient()
	client.errors["sendMessage"] = &gotgbot.TelegramError{
		Method:      "sendMessage",
		Code:        http.StatusTooManyRequests,
		Description: "Too Many Requests: retry after 27",
	}
	hook := captureCaptchaLogs(t)

	if err := tapCaptcha(newModuleTestBot(client), attempt, attempt.Answer); err != nil {
		t.Fatalf("captchaVerifyCallback() error = %v", err)
	}
	calls := client.callsFor("sendMessage")
	if len(calls) != 2 {
		t.Fatalf("sendMessage calls = %d, want verification notice and welcome", len(calls))
	}
	assertParams(t, calls[1], map[string]any{"chat_id": chatID, "text": "Welcome Member"})
	assertCaptchaLogLevel(t, hook, "Failed to send welcome message after captcha verification", log.WarnLevel)
}

func captureCaptchaLogs(t *testing.T) *logrustest.Hook {
	t.Helper()
	logger := log.StandardLogger()
	previousHooks := logger.ReplaceHooks(make(log.LevelHooks))
	previousLevel := logger.GetLevel()
	logger.SetLevel(log.WarnLevel)
	t.Cleanup(func() {
		logger.ReplaceHooks(previousHooks)
		logger.SetLevel(previousLevel)
	})
	return logrustest.NewGlobal()
}

func assertCaptchaLogLevel(t *testing.T, hook *logrustest.Hook, message string, want log.Level) {
	t.Helper()
	count := 0
	for _, entry := range hook.AllEntries() {
		if strings.HasPrefix(entry.Message, message+": ") {
			count++
			if entry.Level != want {
				t.Errorf("%q logged at %s, want %s", message, entry.Level, want)
			}
		}
	}
	if count != 1 {
		t.Errorf("found %d log entries for %q, want 1", count, message)
	}
}
