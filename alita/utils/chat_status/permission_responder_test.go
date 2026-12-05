package chat_status

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"

	"github.com/divkix/Alita_Robot/alita/i18n"
)

// A refusal answers a button press on the button and a command in the chat.
func TestPermissionResponderRespond(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ctx    *ext.Context
		btnKey string
		opts   []respondOpt
		want   string
	}{
		{"callback", makeCtxWithCallbackQuery(), "chat_status_restrict_button_error", nil, "answerCallbackQuery"},
		{"message", makeCtxWithMessage("supergroup"), "chat_status_restrict_button_error", nil, "sendMessage"},
		{"reply", makeCtxWithMessage("supergroup"), "", []respondOpt{WithReply()}, "sendMessage"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &recordingChatStatusClient{}
			r := NewPermissionResponder(newRecordingChatStatusBot(999, client))
			if r.Respond(tc.ctx, "chat_status_restrict_cmd_error", tc.btnKey, tc.opts...) {
				t.Error("Respond() = true, want false")
			}
			if len(client.calls) != 1 || client.calls[0] != tc.want {
				t.Errorf("requests = %v, want one %s", client.calls, tc.want)
			}
		})
	}
}

// permissionSendErrorClient fails sends while retaining the normal chat fixture responses.
type permissionSendErrorClient struct {
	chatStatusBotClient
	err error
}

func (c permissionSendErrorClient) RequestWithContext(ctx context.Context, token, method string, params map[string]any, opts *gotgbot.RequestOpts) (json.RawMessage, error) {
	if method == "sendMessage" {
		return nil, c.err
	}
	return c.chatStatusBotClient.RequestWithContext(ctx, token, method, params, opts)
}

func TestPermissionResponderRespondSendErrorLogLevel(t *testing.T) {
	tr, err := i18n.NewTestTranslator("chat_status_user_admin_cmd_error: Admin required")
	if err != nil {
		t.Fatal(err)
	}
	logger := log.StandardLogger()
	oldHooks := logger.ReplaceHooks(make(log.LevelHooks))
	oldLevel := logger.GetLevel()
	t.Cleanup(func() {
		logger.ReplaceHooks(oldHooks)
		logger.SetLevel(oldLevel)
	})
	logger.SetLevel(log.WarnLevel)
	hook := logtest.NewGlobal()
	for _, tc := range []struct {
		name      string
		errText   string
		wantLevel log.Level
	}{
		{"expected", "Bad Request: not enough rights to send text messages to the chat", log.WarnLevel},
		{"unexpected", "unexpected transport failure", log.ErrorLevel},
	} {
		for _, fallback := range []bool{true, false} {
			path := "direct"
			if fallback {
				path = "fallback"
			}
			t.Run(tc.name+"/"+path, func(t *testing.T) {
				hook.Reset()
				bot := newChatStatusBot(999)
				bot.BotClient = permissionSendErrorClient{err: errors.New(tc.errText)}
				opts := []respondOpt{WithTranslator(tr)}
				if fallback {
					opts = append(opts, WithReplyFallback())
				}
				NewPermissionResponder(bot).Respond(makeCtxWithMessage("supergroup"), "chat_status_user_admin_cmd_error", "", opts...)
				found := false
				for _, entry := range hook.AllEntries() {
					if tc.wantLevel == log.WarnLevel && entry.Level <= log.ErrorLevel {
						t.Errorf("unexpected error-level log: %s", entry.Message)
					}
					if strings.HasPrefix(entry.Message, "sendMessage ") {
						found = true
						if entry.Level != tc.wantLevel {
							t.Errorf("send failure level = %s, want %s", entry.Level, tc.wantLevel)
						}
					}
				}
				if !found {
					t.Fatal("missing send failure log")
				}
			})
		}
	}
}
