package extraction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/i18n"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
)

type extractionBotCall struct {
	method string
	params map[string]any
}

type extractionBotClient struct {
	calls  []extractionBotCall
	errors map[string]error
}

func (c *extractionBotClient) RequestWithContext(_ context.Context, _ string, method string, params map[string]any, _ *gotgbot.RequestOpts) (json.RawMessage, error) {
	copied := make(map[string]any, len(params))
	for key, value := range params {
		copied[key] = value
	}
	c.calls = append(c.calls, extractionBotCall{method: method, params: copied})

	if err := c.errors[method]; err != nil {
		return nil, err
	}
	switch method {
	case "getChat":
		return json.RawMessage(
			`{"id":555123,"type":"private","first_name":"Fetched","username":"fallbackuser"}`,
		), nil
	case "sendMessage":
		return json.RawMessage(
			`{"message_id":42,"date":1,"chat":{"id":42,"type":"private","first_name":"Tester"}}`,
		), nil
	default:
		return json.RawMessage(`true`), nil
	}
}

func (c *extractionBotClient) GetAPIURL(*gotgbot.RequestOpts) string {
	return gotgbot.DefaultAPIURL
}

func (c *extractionBotClient) FileURL(token string, path string, _ *gotgbot.RequestOpts) string {
	return gotgbot.DefaultAPIURL + "/file/bot" + token + "/" + path
}

func (c *extractionBotClient) callsFor(method string) []extractionBotCall {
	var calls []extractionBotCall
	for _, call := range c.calls {
		if call.method == method {
			calls = append(calls, call)
		}
	}
	return calls
}

func newExtractionBot(client *extractionBotClient) *gotgbot.Bot {
	if client.errors == nil {
		client.errors = make(map[string]error)
	}
	return &gotgbot.Bot{
		Token:     "123:test",
		BotClient: client,
		User: gotgbot.User{
			Id:       123,
			IsBot:    true,
			Username: "ExtractionBot",
		},
	}
}

func newExtractionContext(bot *gotgbot.Bot, text string) *ext.Context {
	user := gotgbot.User{Id: 42, FirstName: "Tester"}
	chat := gotgbot.Chat{Id: 42, Type: "private", FirstName: "Tester"}
	msg := &gotgbot.Message{
		MessageId: 99,
		Date:      1,
		Chat:      chat,
		From:      &user,
		Text:      text,
	}
	return ext.NewContext(bot, &gotgbot.Update{UpdateId: 1, Message: msg}, nil)
}

func TestMain(m *testing.M) {
	cache.SetMarshal(nil)

	dbFile, err := os.CreateTemp("", "alita_extraction_test_*.db")
	if err != nil {
		fmt.Printf("temp file creation failed: %v\n", err)
		os.Exit(1)
	}
	dbFileName := dbFile.Name()
	if closeErr := dbFile.Close(); closeErr != nil {
		fmt.Printf("temp file close failed: %v\n", closeErr)
		os.Exit(1)
	}

	sqliteDB, err := gorm.Open(sqlite.Open(dbFileName), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		fmt.Printf("SQLite init failed: %v\n", err)
		os.Exit(1)
	}
	db.DB = sqliteDB

	if err := db.DB.AutoMigrate(&db.User{}, &db.Chat{}, &models.ChannelSettings{}); err != nil {
		fmt.Printf("AutoMigrate failed: %v\n", err)
		os.Exit(1)
	}

	exitCode := m.Run()

	if sqlDB, err := db.DB.DB(); err == nil {
		_ = sqlDB.Close()
	}
	_ = os.Remove(dbFileName)
	os.Exit(exitCode)
}

func TestExtractQuotes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name                    string
		sentence                string
		matchQuotes, matchWord  bool
		wantInQuotes, wantAfter string
	}{
		{"quoted text", `"hello world" remaining`, true, false, "hello world", "remaining"},
		{"first word", "firstword rest of text", false, true, "firstword", "rest of text"},
		{"empty string", "", true, true, "", ""},
		{"both flags false", "some text here", false, false, "", ""},
		{"unmatched opening quote", `"hello`, true, false, "", ""},
		{"unquoted text with only matchQuotes", "some word here", true, false, "", ""},
		{"space before the quote", ` "hello" after`, true, false, "", ""},
		{"quotes win over word", `"quoted content" after`, true, true, "quoted content", "after"},
		{"special characters in quotes", `"hello & <world>" rest`, true, false, "hello & <world>", "rest"},
		{"emoji in quotes", `"hello 🌍" world`, true, false, "hello 🌍", "world"},
		{"multiline quote", "\"hello\nworld\" after", true, false, "hello\nworld", "after"},
		{"only the first quote", `"first" "second"`, true, false, "first", `"second"`},
		{"quote without remainder", `"onlythis"`, true, false, "onlythis", ""},
		// \s? consumes one space after the quote; any more stay in afterWord.
		{"quote and one trailing space", "\"hello\" ", true, false, "hello", ""},
		{"quote and several trailing spaces", `"onlythis"   `, true, false, "onlythis", "  "},
		{"word without remainder", "onlyword", false, true, "onlyword", ""},
		{"word with hyphen, underscore and digits", "hello-world_123 rest", false, true, "hello-world_123", "rest"},
		{"leading whitespace before the word", "   word rest", false, true, "word", "rest"},
		// The word pattern has no '@', so it stops there.
		{"word stops at an at-sign", "test@example.com", false, true, "test", "@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gotIn, gotAfter := ExtractQuotes(tc.sentence, tc.matchQuotes, tc.matchWord)
			if gotIn != tc.wantInQuotes {
				t.Errorf("inQuotes: got %q, want %q", gotIn, tc.wantInQuotes)
			}
			if gotAfter != tc.wantAfter {
				t.Errorf("afterWord: got %q, want %q", gotAfter, tc.wantAfter)
			}
		})
	}
}

func TestIdFromReply(t *testing.T) {
	t.Parallel()

	t.Run("nil ReplyToMessage returns zero and empty string", func(t *testing.T) {
		t.Parallel()
		msg := &gotgbot.Message{
			Text:           "/cmd reason text",
			ReplyToMessage: nil,
		}
		gotId, gotText := IdFromReply(msg)
		if gotId != 0 {
			t.Errorf("userId: got %d, want 0", gotId)
		}
		if gotText != "" {
			t.Errorf("text: got %q, want \"\"", gotText)
		}
	})

	t.Run("valid reply with From set returns sender ID and text", func(t *testing.T) {
		t.Parallel()
		msg := &gotgbot.Message{
			Text: "/cmd reason text",
			ReplyToMessage: &gotgbot.Message{
				From: &gotgbot.User{Id: 42},
			},
		}
		gotId, gotText := IdFromReply(msg)
		if gotId != 42 {
			t.Errorf("userId: got %d, want 42", gotId)
		}
		if gotText != "reason text" {
			t.Errorf("text: got %q, want \"reason text\"", gotText)
		}
	})

	t.Run("reply with no spaces in command text returns sender ID with empty text", func(t *testing.T) {
		t.Parallel()
		msg := &gotgbot.Message{
			Text: "/cmd",
			ReplyToMessage: &gotgbot.Message{
				From: &gotgbot.User{Id: 99},
			},
		}
		gotId, gotText := IdFromReply(msg)
		if gotId != 99 {
			t.Errorf("userId: got %d, want 99", gotId)
		}
		if gotText != "" {
			t.Errorf("text: got %q, want \"\"", gotText)
		}
	})

	t.Run("reply from SenderChat channel returns channel ID", func(t *testing.T) {
		t.Parallel()
		const channelId int64 = -1001234567890
		msg := &gotgbot.Message{
			Text: "/ban spam",
			ReplyToMessage: &gotgbot.Message{
				SenderChat: &gotgbot.Chat{Id: channelId},
			},
		}
		gotId, gotText := IdFromReply(msg)
		if gotId != channelId {
			t.Errorf("userId: got %d, want %d", gotId, channelId)
		}
		if gotText != "spam" {
			t.Errorf("text: got %q, want \"spam\"", gotText)
		}
	})

	t.Run("reply with SenderChat and dummy From prefers chat ID", func(t *testing.T) {
		t.Parallel()
		const channelId int64 = -1001234567891
		msg := &gotgbot.Message{
			Text: "/ban channel spam",
			ReplyToMessage: &gotgbot.Message{
				Chat:       gotgbot.Chat{Id: -10044, Type: "supergroup", Title: "Group"},
				From:       &gotgbot.User{Id: 136817688, IsBot: true, FirstName: "SendAsChannel"},
				SenderChat: &gotgbot.Chat{Id: channelId, Type: "channel", Title: "Sender Channel"},
			},
		}

		gotId, gotText := IdFromReply(msg)
		if gotId != channelId {
			t.Errorf("userId: got %d, want SenderChat ID %d", gotId, channelId)
		}
		if gotText != "channel spam" {
			t.Errorf("text: got %q, want \"channel spam\"", gotText)
		}
	})

}

// ExtractChat looks a chat up by ID or username and answers in the chat when
// it cannot.
func TestExtractChat(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		text                     string
		lookupFails, wantChat    bool
		wantLookups, wantReplies int
	}{
		{"numeric id", "/chat 555123", false, true, 1, 0},
		{"numeric id not found", "/connect 555123", true, false, 1, 1},
		{"username", "/connect @fallbackuser", false, true, 1, 0},
		{"username not found", "/connect @missing", true, false, 1, 1},
		{"no argument", "/chat", false, false, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &extractionBotClient{}
			if tc.lookupFails {
				client.errors = map[string]error{"getChat": errors.New("chat not found")}
			}
			bot := newExtractionBot(client)

			chat := ExtractChat(bot, newExtractionContext(bot, tc.text))
			if tc.wantChat && (chat == nil || chat.Id != 555123) {
				t.Fatalf("ExtractChat() = %#v, want chat 555123", chat)
			}
			if !tc.wantChat && chat != nil {
				t.Fatalf("ExtractChat() = %#v, want nil", chat)
			}
			if n := len(client.callsFor("getChat")); n != tc.wantLookups {
				t.Errorf("getChat calls = %d, want %d", n, tc.wantLookups)
			}
			if n := len(client.callsFor("sendMessage")); n != tc.wantReplies {
				t.Errorf("sendMessage calls = %d, want %d", n, tc.wantReplies)
			}
		})
	}
}

func TestGetUserIdUsesDatabaseBeforeTelegramFallback(t *testing.T) {
	if err := db.DB.Create(&db.User{UserId: 987654, UserName: "knownuser", Name: "Known"}).Error; err != nil {
		t.Fatalf("Create known user failed: %v", err)
	}
	client := &extractionBotClient{}
	bot := newExtractionBot(client)

	if got := GetUserId(bot, "@knownuser"); got != 987654 {
		t.Fatalf("GetUserId(@knownuser) = %d, want 987654", got)
	}
	if calls := client.callsFor("getChat"); len(calls) != 0 {
		t.Fatalf("getChat calls = %d, want DB hit without Telegram fallback", len(calls))
	}

	if got := GetUserId(bot, "@fallbackuser"); got != 555123 {
		t.Fatalf("GetUserId(@fallbackuser) = %d, want Telegram fallback id 555123", got)
	}
	if calls := client.callsFor("getChat"); len(calls) != 1 {
		t.Fatalf("getChat calls = %d, want one Telegram fallback", len(calls))
	}
}

func TestExtractUserAndTextFromGotgbotMessageShapes(t *testing.T) {
	client := &extractionBotClient{}
	bot := newExtractionBot(client)

	t.Run("reply without args uses replied sender", func(t *testing.T) {
		ctx := newExtractionContext(bot, "/ban")
		ctx.EffectiveMessage.ReplyToMessage = &gotgbot.Message{
			From: &gotgbot.User{Id: 1234, FirstName: "Reply Target"},
		}

		gotID, gotText := ExtractUserAndText(bot, ctx)
		if gotID != 1234 || gotText != "" {
			t.Fatalf("ExtractUserAndText(reply) = (%d, %q), want (1234, \"\")", gotID, gotText)
		}
	})

	t.Run("channel id argument is accepted as id", func(t *testing.T) {
		ctx := newExtractionContext(bot, "/ban -1001234567890 channel raid")

		gotID, gotText := ExtractUserAndText(bot, ctx)
		if gotID != -1001234567890 || gotText != "channel raid" {
			t.Fatalf("ExtractUserAndText(channel) = (%d, %q), want channel id and reason", gotID, gotText)
		}
	})

	t.Run("non-ascii text mention keeps the full suffix", func(t *testing.T) {
		// Telegram counts entity offsets and lengths in UTF-16 units; the
		// parsed entity exposes them in bytes, so the two must not be mixed.
		ctx := newExtractionContext(bot, "/ban Иван entity reason")
		ctx.EffectiveMessage.Entities = []gotgbot.MessageEntity{
			{
				Type:   "text_mention",
				Offset: 5,
				Length: 4,
				User:   &gotgbot.User{Id: 889000, FirstName: "Иван"},
			},
		}

		gotID, gotText := ExtractUserAndText(bot, ctx)
		if gotID != 889000 || gotText != " entity reason" {
			t.Fatalf("ExtractUserAndText(non-ascii text mention) = (%d, %q), want mention id and full suffix", gotID, gotText)
		}
	})
}

// In a forum topic every message replies to the topic's creation message;
// that reply names nobody, while a reply to an ordinary topic message does.
func TestExtractUserAndTextInForumTopic(t *testing.T) {
	bot := newExtractionBot(&extractionBotClient{})
	topicRoot := &gotgbot.Message{
		MessageId:         7,
		From:              &gotgbot.User{Id: 4242, FirstName: "Topic Creator"},
		ForumTopicCreated: &gotgbot.ForumTopicCreated{Name: "Topic"},
	}
	ordinary := &gotgbot.Message{
		MessageId: 50, MessageThreadId: 7, IsTopicMessage: true,
		From: &gotgbot.User{Id: 5151, FirstName: "Member"},
	}
	for _, tc := range []struct {
		name, text string
		reply      *gotgbot.Message
		wantID     int64
		wantText   string
	}{
		{"topic root, no arguments", "/ban", topicRoot, 0, ""},
		{"topic root, reason only", "/ban spamming links", topicRoot, 0, ""},
		{"ordinary topic reply, no arguments", "/ban", ordinary, 5151, ""},
		{"ordinary topic reply, reason only", "/ban spamming links", ordinary, 5151, "spamming links"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := newExtractionContext(bot, tc.text)
			ctx.EffectiveMessage.IsTopicMessage, ctx.EffectiveMessage.MessageThreadId = true, 7
			ctx.EffectiveMessage.ReplyToMessage = tc.reply

			gotID, gotText := ExtractUserAndText(bot, ctx)
			if gotID != tc.wantID || gotText != tc.wantText {
				t.Fatalf("ExtractUserAndText(%q) = (%d, %q), want (%d, %q)", tc.text, gotID, gotText, tc.wantID, tc.wantText)
			}
		})
	}
}

// A user the arguments name is the target even when the command is also a
// reply; the reply's author is the target only when the arguments name nobody.
func TestExtractUserAndTextNamedUserBeatsReply(t *testing.T) {
	if err := db.DB.Create(&db.User{UserId: 777555, UserName: "namedtarget", Name: "Alice"}).Error; err != nil {
		t.Fatalf("Create named user failed: %v", err)
	}
	mention := []gotgbot.MessageEntity{{
		Type: "text_mention", Offset: 5, Length: 5,
		User: &gotgbot.User{Id: 888777, FirstName: "Alice"},
	}}
	for _, tc := range []struct {
		name, text string
		entities   []gotgbot.MessageEntity
		wantID     int64
		wantText   string
	}{
		{"numeric id", "/ban 555123 spam", nil, 555123, "spam"},
		{"known username", "/ban @namedtarget spam", nil, 777555, "spam"},
		{"text mention", "/ban Alice spam", mention, 888777, " spam"},
		{"reason only", "/ban spam", nil, 1234, "spam"},
		{"unknown username", "/ban @nobodyhere spam", nil, -1, ""},
	} {
		for _, withReply := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, reply=%v", tc.name, withReply), func(t *testing.T) {
				client := &extractionBotClient{errors: map[string]error{"getChat": errors.New("chat not found")}}
				bot := newExtractionBot(client)
				ctx := newExtractionContext(bot, tc.text)
				ctx.EffectiveMessage.Entities = tc.entities
				wantID, wantText := tc.wantID, tc.wantText
				if withReply {
					ctx.EffectiveMessage.ReplyToMessage = &gotgbot.Message{
						MessageId: 5, From: &gotgbot.User{Id: 1234, FirstName: "Bob"},
					}
				} else if wantID == 1234 {
					wantID, wantText = 0, ""
				}

				gotID, gotText := ExtractUserAndText(bot, ctx)
				if gotID != wantID || gotText != wantText {
					t.Fatalf("ExtractUserAndText(%q) = (%d, %q), want (%d, %q)", tc.text, gotID, gotText, wantID, wantText)
				}
				wantReplies := 0
				if wantID == -1 {
					wantReplies = 1
				}
				if calls := client.callsFor("sendMessage"); len(calls) != wantReplies {
					t.Fatalf("sendMessage calls = %d, want %d (user-not-found answer only on refusal)", len(calls), wantReplies)
				}
			})
		}
	}
}

func TestGetUserInfoChecksUsersAndChannels(t *testing.T) {
	if err := db.DB.Create(&db.User{UserId: 888123, UserName: "infouser", Name: "Info User"}).Error; err != nil {
		t.Fatalf("Create info user failed: %v", err)
	}
	if err := db.DB.Create(&models.ChannelSettings{
		ChatId:      -1001234567891,
		Username:    "infochannel",
		ChannelName: "Info Channel",
	}).Error; err != nil {
		t.Fatalf("Create info channel failed: %v", err)
	}

	username, name, found := GetUserInfo(888123)
	if !found || username != "infouser" || name != "Info User" {
		t.Fatalf("GetUserInfo(user) = (%q, %q, %v), want infouser/Info User/true", username, name, found)
	}

	username, name, found = GetUserInfo(-1001234567891)
	if !found || username != "infochannel" || name != "Info Channel" {
		t.Fatalf("GetUserInfo(channel) = (%q, %q, %v), want infochannel/Info Channel/true", username, name, found)
	}

	username, name, found = GetUserInfo(404404)
	if found || username != "" || name != "" {
		t.Fatalf("GetUserInfo(missing) = (%q, %q, %v), want empty/empty/false", username, name, found)
	}
}

func TestExtractTimeParsesValidInputAndRepliesForErrors(t *testing.T) {
	enYAML, err := os.ReadFile("../../../locales/en.yml")
	if err != nil {
		t.Fatalf("read en.yml: %v", err)
	}
	restore, err := i18n.OverrideLocalesForTest(map[string]string{"en": string(enYAML)})
	if err != nil {
		t.Fatalf("OverrideLocalesForTest: %v", err)
	}
	t.Cleanup(restore)

	client := &extractionBotClient{}
	bot := newExtractionBot(client)
	ctx := newExtractionContext(bot, "/tban 2h reason")

	banTime, timeStr, reason := ExtractTimeAt(bot, ctx, "2h reason", time.Now().Unix())
	if banTime <= 0 {
		t.Fatalf("banTime = %d, want future unix timestamp", banTime)
	}
	if timeStr != "2 hours" {
		t.Fatalf("timeStr = %q, want 2 hours", timeStr)
	}
	if reason != "reason" {
		t.Fatalf("reason = %q, want reason", reason)
	}
	if calls := client.callsFor("sendMessage"); len(calls) != 0 {
		t.Fatalf("sendMessage calls = %d, want no error reply for valid time", len(calls))
	}

	for _, input := range []string{"", "xh", "2y", "53w"} {
		ExtractTimeAt(bot, ctx, input, time.Now().Unix())
	}
	if calls := client.callsFor("sendMessage"); len(calls) != 4 {
		t.Fatalf("sendMessage calls = %d, want one reply per invalid duration", len(calls))
	}
}

func TestIdFromReply_NilSender(t *testing.T) {
	t.Parallel()

	// gotgbot Message.GetSender() never returns nil; it always returns &Sender{}.
	// When both From and SenderChat are nil, Sender.Id() returns 0.
	// The function still extracts text from the parent message.
	msg := &gotgbot.Message{
		Text: "/cmd reason",
		ReplyToMessage: &gotgbot.Message{
			From:       nil,
			SenderChat: nil,
		},
	}
	gotId, gotText := IdFromReply(msg)
	if gotId != 0 {
		t.Errorf("expected userId=0 for nil sender, got %d", gotId)
	}
	if gotText != "reason" {
		t.Errorf("expected text 'reason' for nil sender, got %q", gotText)
	}
}

func TestParseTemporaryDuration(t *testing.T) {
	t.Parallel()

	const now int64 = 1_700_000_000

	tests := []struct {
		name        string
		input       string
		wantBanTime int64
		wantAmount  int64
		wantUnit    string
		wantReason  string
		wantErr     error
	}{
		{
			name:        "minutes with reason",
			input:       "15m repeated spam",
			wantBanTime: now + 15*60,
			wantAmount:  15,
			wantUnit:    "minute",
			wantReason:  "repeated spam",
		},
		{
			name:        "hours without reason",
			input:       "2h",
			wantBanTime: now + 2*60*60,
			wantAmount:  2,
			wantUnit:    "hour",
		},
		{
			name:        "days joins multi word reason",
			input:       "3d raid cleanup needed",
			wantBanTime: now + 3*24*60*60,
			wantAmount:  3,
			wantUnit:    "day",
			wantReason:  "raid cleanup needed",
		},
		{
			name:        "weeks",
			input:       "4w long cooldown",
			wantBanTime: now + 4*7*24*60*60,
			wantAmount:  4,
			wantUnit:    "week",
			wantReason:  "long cooldown",
		},
		{
			name:    "empty input",
			input:   " \t\n ",
			wantErr: errNoTimeSpecified,
		},
		{
			name:    "invalid amount",
			input:   "xw bad amount",
			wantErr: errInvalidTimeAmount,
		},
		{
			name:    "invalid type",
			input:   "10y bad unit",
			wantErr: errInvalidTimeType,
		},
		{
			name:        "maximum duration",
			input:       "366d longest temporary ban",
			wantBanTime: now + 366*24*60*60,
			wantAmount:  366,
			wantUnit:    "day",
			wantReason:  "longest temporary ban",
		},
		{
			name:    "over maximum duration",
			input:   "367d too long",
			wantErr: errTimeLimitExceeded,
		},
		{
			name:    "zero amount",
			input:   "0h already elapsed",
			wantErr: errInvalidTimeAmount,
		},
		{
			name:    "negative amount",
			input:   "-1h already elapsed",
			wantErr: errInvalidTimeAmount,
		},
		{
			name:    "multiplication overflow",
			input:   "9223372036854775807w too large",
			wantErr: errTimeLimitExceeded,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			gotBanTime, gotAmount, gotUnit, gotReason, gotErr := parseTemporaryDuration(tc.input, now)
			if !errors.Is(gotErr, tc.wantErr) {
				t.Fatalf("parseTemporaryDuration() err = %v, want %v", gotErr, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if gotBanTime != tc.wantBanTime {
				t.Fatalf("banTime = %d, want %d", gotBanTime, tc.wantBanTime)
			}
			if gotAmount != tc.wantAmount || gotUnit != tc.wantUnit {
				t.Fatalf("amount, unit = %d, %q, want %d, %q", gotAmount, gotUnit, tc.wantAmount, tc.wantUnit)
			}
			if gotReason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", gotReason, tc.wantReason)
			}
		})
	}
}

func TestDurationUnitKeyFollowsLocalePluralRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		langCode string
		amount   int64
		want     string
	}{
		{"en", 1, "common_time_minute"},
		{"en", 2, "common_time_minutes"},
		{"en", 21, "common_time_minutes"},
		{"ru", 1, "common_time_minute"},
		{"ru", 2, "common_time_minutes_few"},
		{"ru", 5, "common_time_minutes"},
		{"ru", 11, "common_time_minutes"},
		{"ru", 12, "common_time_minutes"},
		{"ru", 21, "common_time_minute"},
		{"ru", 22, "common_time_minutes_few"},
		{"ru", 111, "common_time_minutes"},
		{"ru", 112, "common_time_minutes"},
		{"ru", 122, "common_time_minutes_few"},
	}
	for _, tc := range tests {
		if got := durationUnitKey(tc.langCode, "minute", tc.amount); got != tc.want {
			t.Errorf("durationUnitKey(%q, minute, %d) = %q, want %q", tc.langCode, tc.amount, got, tc.want)
		}
	}
}

// Every key durationUnitKey can pick must exist in that locale itself: a missing
// one falls back to English and ships an English unit in a translated reply.
func TestDurationUnitKeysResolveInEveryLocale(t *testing.T) {
	paths, err := filepath.Glob("../../../locales/*.yml")
	if err != nil {
		t.Fatalf("glob locales: %v", err)
	}
	for _, path := range paths {
		langCode := strings.TrimSuffix(filepath.Base(path), ".yml")
		if langCode == "config" {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		locales := map[string]string{"en": "{}", langCode: string(content)}
		restore, err := i18n.OverrideLocalesForTest(locales)
		if err != nil {
			t.Fatalf("OverrideLocalesForTest(%s): %v", langCode, err)
		}
		tr := i18n.MustNewTranslator(langCode)
		checked := make(map[string]bool)
		for _, unit := range []string{"minute", "hour", "day", "week"} {
			for amount := int64(1); amount <= 125; amount++ {
				key := durationUnitKey(langCode, unit, amount)
				if checked[key] {
					continue
				}
				checked[key] = true
				if text, _ := tr.GetString(key); text == "" {
					t.Errorf("%s: %s (first needed for %d) is missing", langCode, key, amount)
				}
			}
		}
		restore()
	}
}
