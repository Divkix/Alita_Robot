package helpers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/divkix/Alita_Robot/alita/utils/helpers"
	"github.com/divkix/Alita_Robot/alita/utils/media"
)

type telegramHelperBotClient struct {
	errors map[string]error
	calls  map[string]int
}

func newTelegramHelperBotClient() *telegramHelperBotClient {
	return &telegramHelperBotClient{
		errors: make(map[string]error),
		calls:  make(map[string]int),
	}
}

func (c *telegramHelperBotClient) RequestWithContext(_ context.Context, _ string, method string, _ map[string]any, _ *gotgbot.RequestOpts) (json.RawMessage, error) {
	c.calls[method]++
	if err := c.errors[method]; err != nil {
		return nil, err
	}
	switch method {
	case "sendMessage":
		return json.RawMessage(`{"message_id":1,"date":1,"chat":{"id":-1001,"type":"supergroup","title":"Helpers"}}`), nil
	default:
		return json.RawMessage(`true`), nil
	}
}

func (c *telegramHelperBotClient) GetAPIURL(*gotgbot.RequestOpts) string {
	return gotgbot.DefaultAPIURL
}

func (c *telegramHelperBotClient) FileURL(token string, path string, _ *gotgbot.RequestOpts) string {
	return gotgbot.DefaultAPIURL + "/file/bot" + token + "/" + path
}

func newTelegramHelperBot(client *telegramHelperBotClient) *gotgbot.Bot {
	return &gotgbot.Bot{
		Token:     "999:test",
		BotClient: client,
		User:      gotgbot.User{Id: 999, IsBot: true, Username: "HelperBot"},
	}
}

func TestDeleteMessageWithErrorHandlingSuppressesExpectedTelegramErrors(t *testing.T) {
	for _, errText := range []string{
		"Bad Request: message to delete not found",
		"Bad Request: message can't be deleted",
	} {
		t.Run(errText, func(t *testing.T) {
			client := newTelegramHelperBotClient()
			client.errors["deleteMessage"] = fmt.Errorf("%s", errText)
			bot := newTelegramHelperBot(client)

			if err := helpers.DeleteMessageWithErrorHandling(bot, -1001, 55); err != nil {
				t.Fatalf("DeleteMessageWithErrorHandling() error = %v, want nil", err)
			}
			if client.calls["deleteMessage"] != 1 {
				t.Fatalf("deleteMessage calls = %d, want 1", client.calls["deleteMessage"])
			}
		})
	}
}

func TestDeleteMessageWithErrorHandlingWrapsUnexpectedError(t *testing.T) {
	client := newTelegramHelperBotClient()
	client.errors["deleteMessage"] = fmt.Errorf("Internal Server Error")
	bot := newTelegramHelperBot(client)

	err := helpers.DeleteMessageWithErrorHandling(bot, -1001, 55)
	if err == nil {
		t.Fatal("DeleteMessageWithErrorHandling() error = nil, want wrapped error")
	}
	if !strings.Contains(err.Error(), "failed to delete message 55 in chat -1001") {
		t.Fatalf("DeleteMessageWithErrorHandling() error = %v, want context", err)
	}
}

func TestSendMessageWithErrorHandlingSuppressesPermissionErrors(t *testing.T) {
	client := newTelegramHelperBotClient()
	client.errors["sendMessage"] = fmt.Errorf("Bad Request: CHAT_WRITE_FORBIDDEN")
	bot := newTelegramHelperBot(client)

	msg, err := helpers.SendMessageWithErrorHandling(bot, -1001, "hello", nil)
	if err != nil {
		t.Fatalf("SendMessageWithErrorHandling() error = %v, want nil", err)
	}
	if msg != nil {
		t.Fatalf("SendMessageWithErrorHandling() msg = %#v, want nil for suppressed error", msg)
	}
}

func TestSendMessageWithErrorHandlingWrapsUnexpectedError(t *testing.T) {
	client := newTelegramHelperBotClient()
	client.errors["sendMessage"] = fmt.Errorf("Internal Server Error")
	bot := newTelegramHelperBot(client)

	msg, err := helpers.SendMessageWithErrorHandling(bot, -1001, "hello", nil)
	if msg != nil {
		t.Fatalf("SendMessageWithErrorHandling() msg = %#v, want nil on error", msg)
	}
	if err == nil {
		t.Fatal("SendMessageWithErrorHandling() error = nil, want wrapped error")
	}
	if !strings.Contains(err.Error(), "failed to send message to chat -1001") {
		t.Fatalf("SendMessageWithErrorHandling() error = %v, want context", err)
	}
}

func TestSendMessageWithErrorHandlingReturnsSentMessage(t *testing.T) {
	client := newTelegramHelperBotClient()
	bot := newTelegramHelperBot(client)

	msg, err := helpers.SendMessageWithErrorHandling(bot, -1001, "hello", nil)
	if err != nil {
		t.Fatalf("SendMessageWithErrorHandling() error = %v, want nil", err)
	}
	if msg == nil || msg.MessageId != 1 {
		t.Fatalf("SendMessageWithErrorHandling() msg = %#v, want sent message", msg)
	}
}

// IsExpectedTelegramError decides whether a handler error is logged at Warn
// instead of Error. One case per group of expected errors.
func TestIsExpectedTelegramError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"empty", errors.New(""), false},
		{"unknown", errors.New("database connection failed"), false},
		{"restricted", errors.New("Bad Request: CHAT_RESTRICTED"), true},
		{"kicked, with context", errors.New("failed: bot was kicked from the group chat"), true},
		{"blocked", errors.New("bot was blocked by the user"), true},
		{"thread gone", errors.New("message thread not found"), true},
		{"chat deactivated", errors.New("group chat was deactivated"), true},
		{"chat upgraded", errors.New("group chat was upgraded to a supergroup"), true},
		{"timeout", errors.New("context deadline exceeded"), true},
		{"missing rights", errors.New("not enough rights to pin"), true},
		{"message gone", errors.New("message to delete not found"), true},
		{"topic closed", errors.New("TOPIC_CLOSED"), true},
		{"wrapped", fmt.Errorf("wrap: %w", errors.New("chat not found")), true},
		// ErrNoPermission is classified as expected so the dispatcher logs it at Warn instead of Error.
		{"media.ErrNoPermission", media.ErrNoPermission, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := helpers.IsExpectedTelegramError(tc.err); got != tc.want {
				t.Fatalf("IsExpectedTelegramError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsPermissionError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		errStr   string
		expected bool
	}{
		{"not enough rights to send text messages", true},
		{"have no rights to send a message", true},
		{"Bad Request: CHAT_WRITE_FORBIDDEN", true},
		{"Forbidden: CHAT_RESTRICTED", true},
		{"need administrator rights in the channel chat", true},
		{"some other error", false},
		{"Bad Request: message is not modified", false},
		{"", false},
	}

	for _, tc := range cases {
		t.Run(tc.errStr, func(t *testing.T) {
			t.Parallel()
			got := helpers.IsPermissionError(tc.errStr)
			if got != tc.expected {
				t.Errorf("IsPermissionError(%q) = %v, want %v", tc.errStr, got, tc.expected)
			}
		})
	}
}
