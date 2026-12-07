//go:build testtools

package modules

import (
	"errors"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	log "github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"

	"github.com/divkix/Alita_Robot/alita/utils/helpers"
)

func TestHelpButtonHandlerEditErrors(t *testing.T) {
	data := encodeCallbackData("helpq", map[string]string{"m": "Help"})
	testCallbackEditErrors(t, DefaultHelpRegistry().helpButtonHandler, data, 0)
}

func TestLanguageCallbackEditErrors(t *testing.T) {
	data := encodeCallbackData("change_language", map[string]string{"l": "es"})
	testCallbackEditErrors(t, languagesModule.langBtnHandler, data, 1)
}

func testCallbackEditErrors(t *testing.T, handler handlers.Response, data string, answersOnEditFailure int) {
	t.Helper()
	useRealLocales(t)
	previousHooks := log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(previousHooks) })
	hook := logrustest.NewGlobal()

	for _, tc := range []struct {
		name        string
		description string
		wantFailure bool
		wantAnswers int
	}{
		{
			name:        "not_modified",
			description: "Bad Request: message is not modified: specified new message content and reply markup are exactly the same as a current content and reply markup of the message",
			wantAnswers: 1,
		},
		{
			name:        "message_not_found",
			description: "Bad Request: message to edit not found",
			wantFailure: true,
			wantAnswers: answersOnEditFailure,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hook.Reset()
			client := newModuleBotClient()
			editErr := &gotgbot.TelegramError{Method: "editMessageText", Code: 400, Description: tc.description}
			client.errors["editMessageText"] = editErr
			bot := newModuleTestBot(client)
			user := gotgbot.User{Id: uniquePositiveUserID(), FirstName: "Member"}
			ctx := newModuleCallbackContext(bot, privateChatOf(user), user, data)

			err := handler(bot, ctx)
			if err != nil && !errors.Is(err, ext.EndGroups) && !errors.Is(err, ext.ContinueGroups) {
				helpers.LogHandlerError(ctx, err)
			}
			if tc.wantFailure {
				if !errors.Is(err, editErr) {
					t.Errorf("callback error = %v, want %v", err, editErr)
				}
			} else {
				if err != ext.EndGroups {
					t.Errorf("callback error = %v, want EndGroups", err)
				}
				for _, entry := range hook.AllEntries() {
					if entry.Level <= log.ErrorLevel {
						t.Errorf("unexpected %s log: %s", entry.Level, entry.Message)
					}
				}
			}
			if calls := len(client.callsFor("answerCallbackQuery")); calls != tc.wantAnswers {
				t.Errorf("answerCallbackQuery calls = %d, want %d", calls, tc.wantAnswers)
			}
			client.onlyCall(t, "editMessageText")
		})
	}
}
