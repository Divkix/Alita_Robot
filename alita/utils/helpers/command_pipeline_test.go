//go:build testtools

package helpers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/message"
	log "github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"

	"github.com/divkix/Alita_Robot/alita/i18n"
	alitaerrors "github.com/divkix/Alita_Robot/alita/utils/errors"
)

func TestBuildCommandContextNilUser(t *testing.T) {
	bot := &gotgbot.Bot{Token: "test"}
	ctx := ext.NewContext(bot, &gotgbot.Update{
		UpdateId: 1,
		Message: &gotgbot.Message{
			MessageId: 1,
			Chat:      gotgbot.Chat{Id: -1001, Type: "supergroup"},
		},
	}, nil)

	c, err := BuildCommandContext(bot, ctx)
	if c != nil {
		t.Fatalf("expected nil CommandContext, got %v", c)
	}
	if !errors.Is(err, ext.EndGroups) {
		t.Fatalf("expected ext.EndGroups, got %v", err)
	}
}

type cpBotClient struct{}

func (cpBotClient) RequestWithContext(_ context.Context, _ string, method string, params map[string]any, _ *gotgbot.RequestOpts) (json.RawMessage, error) {
	switch method {
	case "getChatMember":
		switch fmt.Sprint(params["user_id"]) {
		case "999":
			return json.RawMessage(`{"status":"administrator","user":{"id":999,"is_bot":true,"first_name":"Bot"},"can_change_info":true,"can_restrict_members":true,"can_promote_members":true,"can_pin_messages":true,"can_delete_messages":true,"can_invite_users":true}`), nil
		case "998":
			return json.RawMessage(`{"status":"administrator","user":{"id":998,"is_bot":true,"first_name":"Limited Bot"},"can_change_info":false,"can_restrict_members":false,"can_promote_members":false,"can_pin_messages":false,"can_delete_messages":false,"can_invite_users":false}`), nil
		case "10":
			return json.RawMessage(`{"status":"administrator","user":{"id":10,"is_bot":false,"first_name":"Full Admin"},"can_change_info":true,"can_restrict_members":true,"can_promote_members":true,"can_pin_messages":true,"can_delete_messages":true,"can_invite_users":true}`), nil
		case "12":
			return json.RawMessage(`{"status":"creator","user":{"id":12,"is_bot":false,"first_name":"Owner"}}`), nil
		default:
			return json.RawMessage(`{"status":"member","user":{"id":42,"is_bot":false,"first_name":"Member"}}`), nil
		}
	case "sendMessage":
		return json.RawMessage(`{"message_id":1,"date":1,"chat":{"id":-1001,"type":"supergroup","title":"Test"}}`), nil
	case "getChat":
		return json.RawMessage(`{"id":-1001,"type":"supergroup","title":"Test Chat"}`), nil
	case "getChatAdministrators":
		return json.RawMessage(`[{"status":"administrator","user":{"id":999,"is_bot":true,"first_name":"Bot"}},{"status":"administrator","user":{"id":10,"is_bot":false,"first_name":"Full Admin"}},{"status":"creator","user":{"id":12,"is_bot":false,"first_name":"Owner"}}]`), nil
	default:
		return json.RawMessage(`true`), nil
	}
}

func (cpBotClient) GetAPIURL(*gotgbot.RequestOpts) string { return "https://api.telegram.org" }
func (cpBotClient) FileURL(token string, path string, _ *gotgbot.RequestOpts) string {
	return "https://api.telegram.org/file/bot" + token + "/" + path
}

func newCpBot(id int64) *gotgbot.Bot {
	return &gotgbot.Bot{
		Token:     fmt.Sprintf("%d:test", id),
		BotClient: cpBotClient{},
		User:      gotgbot.User{Id: id, IsBot: true, FirstName: "Bot"},
	}
}

func makeCpContext(chatType string) *ext.Context {
	msg := &gotgbot.Message{
		MessageId: 1,
		Date:      1,
		Chat:      gotgbot.Chat{Id: -1001, Type: chatType, Title: "Test Chat"},
		From:      &gotgbot.User{Id: 42, FirstName: "Member"},
	}
	return ext.NewContext(newCpBot(999), &gotgbot.Update{Message: msg}, nil)
}

func makeCpContextWithUser(chatType string, userId int64) *ext.Context {
	msg := &gotgbot.Message{
		MessageId: 1,
		Date:      1,
		Chat:      gotgbot.Chat{Id: -1001, Type: chatType, Title: "Test Chat"},
		From:      &gotgbot.User{Id: userId, FirstName: "Tester"},
	}
	return ext.NewContext(newCpBot(999), &gotgbot.Update{Message: msg}, nil)
}

// Each check passes for whoever holds the right and fails for anyone else,
// including a context without the user or message the check needs.
func TestCheckFuncs(t *testing.T) {
	asUser := func(id int64) *CommandContext {
		return &CommandContext{Bot: newCpBot(999), Ctx: makeCpContextWithUser("supergroup", id), User: &gotgbot.User{Id: id}}
	}
	asBot := func(id int64) *CommandContext {
		return &CommandContext{Bot: newCpBot(id), Ctx: makeCpContext("supergroup")}
	}
	inviteFrom := func(id int64) *CommandContext {
		return &CommandContext{
			Bot: newCpBot(999),
			Ctx: makeCpContextWithUser("supergroup", id),
			Msg: &gotgbot.Message{From: &gotgbot.User{Id: id}, Chat: gotgbot.Chat{Id: -1001, Type: "supergroup"}},
		}
	}
	empty := func() *CommandContext { return &CommandContext{Bot: newCpBot(999)} }

	for _, tc := range []struct {
		name  string
		check Check
		c     *CommandContext
		want  bool
	}{
		{"RequireGroup in supergroup", RequireGroup(), asBot(999), true},
		{"RequireBotAdmin when bot is admin", RequireBotAdmin(), asBot(999), true},
		{"RequireBotAdmin when bot is not admin", RequireBotAdmin(), asBot(997), false},
		{"CanBotPromote with the right", CanBotPromote(), asBot(999), true},
		{"CanBotPromote without the right", CanBotPromote(), asBot(998), false},
		{"CanBotPin with the right", CanBotPin(), asBot(999), true},
		{"CanBotPin without the right", CanBotPin(), asBot(998), false},
		{"CanBotRestrict with the right", CanBotRestrict(), asBot(999), true},
		{"CanBotRestrict without the right", CanBotRestrict(), asBot(998), false},
		{"CanBotDelete with the right", CanBotDelete(), asBot(999), true},
		{"CanBotDelete without the right", CanBotDelete(), asBot(998), false},
		{"RequireUserAdmin admin", RequireUserAdmin(), asUser(10), true},
		{"RequireUserAdmin member", RequireUserAdmin(), asUser(42), false},
		{"RequireUserAdmin nil user", RequireUserAdmin(), empty(), false},
		{"CanUserPromote with the right", CanUserPromote(), asUser(10), true},
		{"CanUserPromote without the right", CanUserPromote(), asUser(998), false},
		{"CanUserPromote nil user", CanUserPromote(), empty(), false},
		{"CanUserPin with the right", CanUserPin(), asUser(10), true},
		{"CanUserPin without the right", CanUserPin(), asUser(998), false},
		{"CanUserPin nil user", CanUserPin(), empty(), false},
		{"CanUserRestrict admin", CanUserRestrict(), asUser(10), true},
		{"CanUserRestrict member", CanUserRestrict(), asUser(42), false},
		{"CanUserRestrict nil user", CanUserRestrict(), empty(), false},
		{"CanUserDelete admin", CanUserDelete(), asUser(10), true},
		{"CanUserDelete member", CanUserDelete(), asUser(42), false},
		{"CanUserDelete nil user", CanUserDelete(), empty(), false},
		{"RequireUserOwner owner", RequireUserOwner(), asUser(12), true},
		{"RequireUserOwner admin", RequireUserOwner(), asUser(10), false},
		{"RequireUserOwner nil user", RequireUserOwner(), empty(), false},
		{"CanInvite with the right", CanInvite(), inviteFrom(10), true},
		{"CanInvite without the right", CanInvite(), inviteFrom(998), false},
		{"CanInvite nil message", CanInvite(), empty(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.check.Run(tc.c); got != tc.want {
				t.Fatalf("%s returned %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

// sentTextsClient records the text of every sendMessage on top of cpBotClient.
type sentTextsClient struct {
	cpBotClient
	mu    sync.Mutex
	texts []string
}

func (c *sentTextsClient) RequestWithContext(ctx context.Context, token string, method string, params map[string]any, opts *gotgbot.RequestOpts) (json.RawMessage, error) {
	if method == "sendMessage" {
		c.mu.Lock()
		c.texts = append(c.texts, fmt.Sprint(params["text"]))
		c.mu.Unlock()
	}
	return c.cpBotClient.RequestWithContext(ctx, token, method, params, opts)
}

// CanInvite fails both when the bot and when the user lacks invite rights,
// and the reply must name the one that does.
func TestCanInviteBlamesWhoeverLacksTheRight(t *testing.T) {
	raw, err := os.ReadFile("../../../locales/en.yml")
	if err != nil {
		t.Fatalf("read en.yml: %v", err)
	}
	restore, err := i18n.OverrideManagerForTest(string(raw))
	if err != nil {
		t.Fatalf("OverrideManagerForTest: %v", err)
	}
	t.Cleanup(restore)
	tr := i18n.MustNewTranslator("en")

	for _, tt := range []struct {
		name    string
		botID   int64
		wantKey string
	}{
		{name: "user lacks invite rights", botID: 999, wantKey: "chat_status_invite_link_user_error"},
		{name: "bot lacks invite rights", botID: 998, wantKey: "chat_status_invite_link_bot_error"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := &sentTextsClient{}
			bot := &gotgbot.Bot{Token: fmt.Sprintf("%d:test", tt.botID), BotClient: client, User: gotgbot.User{Id: tt.botID, IsBot: true, FirstName: "Bot"}}
			// A private (no username) supergroup and a plain member.
			msg := &gotgbot.Message{
				MessageId: 1,
				Date:      1,
				Chat:      gotgbot.Chat{Id: -1001, Type: "supergroup", Title: "Test Chat"},
				From:      &gotgbot.User{Id: 42, FirstName: "Member"},
			}
			ctx := ext.NewContext(bot, &gotgbot.Update{Message: msg}, nil)

			if CanInvite().Run(&CommandContext{Bot: bot, Ctx: ctx, Msg: msg}) {
				t.Fatal("CanInvite() = true, want false")
			}
			want, _ := tr.GetString(tt.wantKey)
			if want == "" {
				t.Fatalf("en locale has no %s", tt.wantKey)
			}
			if len(client.texts) != 1 || client.texts[0] != want {
				t.Fatalf("replies = %q, want only %q", client.texts, want)
			}
		})
	}
}

func TestWrapCommandWithDisableable(t *testing.T) {
	d := ext.NewDispatcher(&ext.DispatcherOpts{})

	handler := func(_ *CommandContext) error {
		return nil
	}

	cmdsMu.Lock()
	orig := make([]string, len(DisableCmds))
	copy(orig, DisableCmds)
	cmdsMu.Unlock()
	defer func() {
		cmdsMu.Lock()
		DisableCmds = orig
		cmdsMu.Unlock()
	}()

	WrapCommand(d, CommandDescriptor{
		Name:           "testdisableable",
		Disableable:    true,
		RequiredChecks: []Check{},
	}, handler)

	found := false
	cmdsMu.Lock()
	for _, c := range DisableCmds {
		if c == "testdisableable" {
			found = true
			break
		}
	}
	cmdsMu.Unlock()
	if !found {
		t.Fatal("expected testdisableable to be registered as disableable")
	}
}

func TestRegisterWithGroup(t *testing.T) {
	d := ext.NewDispatcher(&ext.DispatcherOpts{})

	called := false
	handler := func(_ *CommandContext) error {
		called = true
		return nil
	}

	cmdDesc := CommandDescriptor{
		Name:    "groupcmd",
		Group:   5,
		Aliases: []string{"groupcmda"},
	}
	WrapCommand(d, cmdDesc, handler)

	bot := newCpBot(999)
	for _, text := range []string{"/groupcmd", "/groupcmda"} {
		called = false
		update := &gotgbot.Update{
			Message: &gotgbot.Message{
				Chat:     gotgbot.Chat{Id: 1, Type: "private", FirstName: "T"},
				From:     &gotgbot.User{Id: 1, FirstName: "U"},
				Text:     text,
				Entities: []gotgbot.MessageEntity{{Type: "bot_command", Offset: 0, Length: int64(len(text))}},
			},
		}
		if err := d.ProcessUpdate(bot, update, nil); err != nil {
			t.Fatalf("ProcessUpdate(%s) error: %v", text, err)
		}
		if !called {
			t.Fatalf("expected handler to be called for %s", text)
		}
	}
}

func TestRunChecksOrder(t *testing.T) {
	calls := []string{}
	mk := func(name string, ret bool) Check {
		return NewCheck(CheckKindAny, func(_ *CommandContext) bool {
			calls = append(calls, name)
			return ret
		})
	}
	c := &CommandContext{}
	if !RunChecks(c, []Check{mk("a", true), mk("b", true)}) {
		t.Fatal("RunChecks all-true = false, want true")
	}
	calls = nil
	if RunChecks(c, []Check{mk("a", true), mk("b", false), mk("c", true)}) {
		t.Fatal("RunChecks with false = true, want false")
	}
	if len(calls) != 2 || calls[0] != "a" || calls[1] != "b" {
		t.Fatalf("RunChecks calls = %v, want [a b] (short-circuit)", calls)
	}
}

// Ending groups after a swap keeps a real error from the dispatcher's error
// handler, so WrapCommand logs it the same way: same message, level and
// fields, so alerts and searches built on that log still see it.
func TestWrapCommandLogsErrorAfterChatSwapLikeDispatcher(t *testing.T) {
	previous := log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(previous) })
	hook := logrustest.NewGlobal()

	cases := []struct {
		name      string
		err       error
		level     log.Level
		message   string
		errorType string
		wantFile  bool
	}{
		{"wrapped error", alitaerrors.Wrap(errors.New("db down"), "save failed"), log.ErrorLevel, "Handler error occurred: ", "*errors.WrappedError", true},
		{"expected Telegram error", errors.New("Forbidden: bot was blocked by the user"), log.WarnLevel, "Expected Telegram API error: ", "*errors.errorString", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hook.Reset()
			d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
			WrapCommand(d, CommandDescriptor{Name: "swapcmd", Group: 3}, func(c *CommandContext) error {
				c.Ctx.EffectiveChat = &gotgbot.Chat{Id: -1001, Type: "supergroup"}
				return tc.err
			})
			update := &gotgbot.Update{UpdateId: 77, Message: &gotgbot.Message{
				MessageId: 101,
				Chat:      gotgbot.Chat{Id: 42, Type: "private", FirstName: "U"},
				From:      &gotgbot.User{Id: 42, FirstName: "U"},
				Text:      "/swapcmd",
				Entities:  []gotgbot.MessageEntity{{Type: "bot_command", Offset: 0, Length: 8}},
			}}
			if err := d.ProcessUpdate(newCpBot(999), update, nil); err != nil {
				t.Fatalf("ProcessUpdate error: %v", err)
			}

			var entry *log.Entry
			for _, e := range hook.AllEntries() {
				if strings.HasPrefix(e.Message, tc.message) {
					entry = e
				}
			}
			if entry == nil {
				t.Fatalf("no %q log entry; got %+v", tc.message, hook.AllEntries())
			}
			if entry.Level != tc.level {
				t.Errorf("level = %s, want %s", entry.Level, tc.level)
			}
			if got := fmt.Sprint(entry.Data["update_id"]); got != "77" {
				t.Errorf("update_id = %s, want 77", got)
			}
			if got := fmt.Sprint(entry.Data["chat_id"]); got != "-1001" {
				t.Errorf("chat_id = %s, want -1001", got)
			}
			if got := fmt.Sprint(entry.Data["error_type"]); got != tc.errorType {
				t.Errorf("error_type = %s, want %s", got, tc.errorType)
			}
			if _, ok := entry.Data["file"]; ok != tc.wantFile {
				t.Errorf("file field present = %v, want %v", ok, tc.wantFile)
			}
		})
	}
}

func TestLogHandlerErrorRateLimitLevel(t *testing.T) {
	previous := log.StandardLogger().ReplaceHooks(make(log.LevelHooks))
	t.Cleanup(func() { log.StandardLogger().ReplaceHooks(previous) })
	hook := logrustest.NewGlobal()

	rateLimit := &gotgbot.TelegramError{Method: "sendMessage", Code: 429, Description: "Too Many Requests: retry after 5"}
	for _, tc := range []struct {
		name string
		err  error
		want log.Level
	}{
		{name: "Telegram 429", err: rateLimit, want: log.WarnLevel},
		{name: "wrapped Telegram 429", err: fmt.Errorf("reply failed: %w", rateLimit), want: log.WarnLevel},
		{name: "unexpected Telegram error", err: &gotgbot.TelegramError{Method: "sendMessage", Code: 500, Description: "Internal Server Error"}, want: log.ErrorLevel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hook.Reset()
			LogHandlerError(nil, tc.err)
			entries := hook.AllEntries()
			if len(entries) != 1 {
				t.Fatalf("log entries = %d, want 1", len(entries))
			}
			if got := entries[0].Level; got != tc.want {
				t.Errorf("log level = %s, want %s", got, tc.want)
			}
		})
	}
}

// A command that points ctx.EffectiveChat at another chat (a PM command acting
// on the connected group) must end handler-group iteration whatever it
// returns: gotgbot hands the same ctx to every later group, whose watchers
// would act on that chat. The command sits in group 3, after any guard a
// module could register in a lower group.
func TestWrapCommandEndsGroupsAfterChatSwap(t *testing.T) {
	const (
		pmID    = 42
		groupID = -1001
	)
	cases := []struct {
		name        string
		swap        bool
		result      func() error
		wantWatcher bool
	}{
		{name: "nil after swap", swap: true, result: func() error { return nil }},
		{name: "error after swap", swap: true, result: func() error { return errors.New("reply failed") }},
		{name: "continue groups after swap", swap: true, result: func() error { return ext.ContinueGroups }},
		{name: "panic after swap", swap: true, result: func() error { panic("boom") }},
		{name: "nil without swap", swap: false, result: func() error { return nil }, wantWatcher: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
			WrapCommand(d, CommandDescriptor{Name: "swapcmd", Group: 3}, func(c *CommandContext) error {
				if tc.swap {
					c.Ctx.EffectiveChat = &gotgbot.Chat{Id: groupID, Type: "supergroup"}
				}
				return tc.result()
			})
			var watcherChats []int64
			d.AddHandlerToGroup(handlers.NewMessage(message.All, func(_ *gotgbot.Bot, ctx *ext.Context) error {
				watcherChats = append(watcherChats, ctx.EffectiveChat.Id)
				return ext.ContinueGroups
			}), 4)

			update := &gotgbot.Update{Message: &gotgbot.Message{
				MessageId: 101,
				Chat:      gotgbot.Chat{Id: pmID, Type: "private", FirstName: "U"},
				From:      &gotgbot.User{Id: pmID, FirstName: "U"},
				Text:      "/swapcmd",
				Entities:  []gotgbot.MessageEntity{{Type: "bot_command", Offset: 0, Length: 8}},
			}}
			if err := d.ProcessUpdate(newCpBot(999), update, nil); err != nil {
				t.Fatalf("ProcessUpdate error: %v", err)
			}
			if ran := len(watcherChats) > 0; ran != tc.wantWatcher {
				t.Fatalf("group-4 watcher ran = %v (chats %v), want %v", ran, watcherChats, tc.wantWatcher)
			}
		})
	}
}
