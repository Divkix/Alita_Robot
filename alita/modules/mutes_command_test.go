package modules

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	"github.com/divkix/Alita_Robot/alita/i18n"
)

func newMuteReplyContext(
	bot *gotgbot.Bot,
	chat gotgbot.Chat,
	admin gotgbot.User,
	target gotgbot.User,
	text string,
) *ext.Context {
	ctx := newModuleMessageContext(bot, chat, admin, text)
	ctx.EffectiveMessage.ReplyToMessage = &gotgbot.Message{
		MessageId: 404,
		Date:      1,
		Chat:      chat,
		From:      &target,
		Text:      "message being muted",
	}
	return ctx
}

func TestMuteReplyRestrictsUserAndSendsUnmuteButton(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, admin := f.client, f.bot, f.chat, f.admin
	target := gotgbot.User{Id: 42, FirstName: "Member"}

	ctx := newMuteReplyContext(bot, chat, admin, target, "/mute noisy")
	if err := mutesModule.mute(bot, ctx); err != ext.EndGroups {
		t.Fatalf("mute error = %v, want EndGroups", err)
	}
	assertMuted(t, client.onlyCall(t, "restrictChatMember"), chat.Id, target.Id)
	calls := client.callsFor("sendMessage")
	if len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want mute confirmation", len(calls))
	}
	if calls[0].Params["reply_markup"] == nil {
		t.Fatal("mute confirmation did not include unmute button")
	}
}

// assertMuted fails unless call restricts userID in chatID.
func assertMuted(t *testing.T, call moduleBotCall, chatID, userID int64) {
	t.Helper()
	assertParams(t, call, targetParams(chatID, userID))
}

// A mute command refused for its target answers once and neither restricts
// nor deletes anything. One case per check: /mute, /tmute and /dmute read the
// target from the arguments, /smute and /unmute take a user only, the first
// four share the target checks and /unmute has its own.
func TestMuteCommandsRefuseInvalidTargets(t *testing.T) {
	for _, tt := range []struct {
		name  string
		text  string
		reply bool // sent as a reply to a member's message
		run   func(*gotgbot.Bot, *ext.Context) error
	}{
		{name: "mute missing target", text: "/mute", run: mutesModule.mute},
		{name: "mute channel id", text: "/mute -1001234567890", run: mutesModule.mute},
		{name: "mute protected service admin", text: "/mute 777000", run: mutesModule.mute},
		{name: "mute bot itself", text: "/mute 999", run: mutesModule.mute},
		{name: "tmute left user", text: "/tmute 13 1h", run: mutesModule.tMute},
		{name: "tmute invalid duration", text: "/tmute nope invalid", reply: true, run: mutesModule.tMute},
		{name: "smute missing target", text: "/smute", run: mutesModule.sMute},
		{name: "smute channel id", text: "/smute -1001234567890", run: mutesModule.sMute},
		{name: "dmute without reply", text: "/dmute 42", run: mutesModule.dMute},
		{name: "unmute left user", text: "/unmute 13", run: mutesModule.unmute},
		{name: "unmute bot itself", text: "/unmute 999", run: mutesModule.unmute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newAdminChatFixture(t)
			ctx := newModuleMessageContext(f.bot, f.chat, f.admin, tt.text)
			if tt.reply {
				ctx = newMuteReplyContext(f.bot, f.chat, f.admin, f.member, tt.text)
			}
			if err := tt.run(f.bot, ctx); err != ext.EndGroups {
				t.Fatalf("%s error = %v, want EndGroups", tt.text, err)
			}
			for _, method := range []string{"restrictChatMember", "deleteMessage"} {
				if calls := f.client.callsFor(method); len(calls) != 0 {
					t.Fatalf("%s calls = %d, want none for a refused target", method, len(calls))
				}
			}
			f.client.onlyCall(t, "sendMessage")
		})
	}
}

func TestTemporaryMuteSetsUntilDate(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, admin := f.client, f.bot, f.chat, f.admin
	target := gotgbot.User{Id: 42, FirstName: "Member"}

	ctx := newMuteReplyContext(bot, chat, admin, target, "/tmute 1h temporary")
	if err := mutesModule.tMute(bot, ctx); err != ext.EndGroups {
		t.Fatalf("tMute error = %v, want EndGroups", err)
	}
	call := client.onlyCall(t, "restrictChatMember")
	assertMuted(t, call, chat.Id, target.Id)
	if call.Params["until_date"] == nil {
		t.Fatalf("restrictChatMember params = %#v, want until_date", call.Params)
	}
}

func TestSilentMuteDeletesCommandMessage(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, admin := f.client, f.bot, f.chat, f.admin
	target := gotgbot.User{Id: 42, FirstName: "Member"}

	ctx := newMuteReplyContext(bot, chat, admin, target, "/smute")
	if err := mutesModule.sMute(bot, ctx); err != ext.EndGroups {
		t.Fatalf("sMute error = %v, want EndGroups", err)
	}
	assertMuted(t, client.onlyCall(t, "restrictChatMember"), chat.Id, target.Id)
	assertParams(t, client.onlyCall(t, "deleteMessage"), map[string]any{"chat_id": chat.Id, "message_id": ctx.EffectiveMessage.MessageId})
}

func TestDeleteMuteDeletesReplyThenRestricts(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, admin := f.client, f.bot, f.chat, f.admin
	target := gotgbot.User{Id: 42, FirstName: "Member"}

	ctx := newMuteReplyContext(bot, chat, admin, target, "/dmute delete this")
	if err := mutesModule.dMute(bot, ctx); err != ext.EndGroups {
		t.Fatalf("dMute reply error = %v, want EndGroups", err)
	}
	assertParams(t, client.onlyCall(t, "deleteMessage"), map[string]any{"chat_id": chat.Id, "message_id": ctx.EffectiveMessage.ReplyToMessage.MessageId})
	assertMuted(t, client.onlyCall(t, "restrictChatMember"), chat.Id, target.Id)
}

func TestUnmuteCommandRestoresPermissions(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, admin := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, admin, "/unmute 42")
	if err := mutesModule.unmute(bot, ctx); err != ext.EndGroups {
		t.Fatalf("unmute error = %v, want EndGroups", err)
	}
	assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(chat.Id, 42))
	if calls := client.callsFor("sendMessage"); len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want unmute confirmation", len(calls))
	}
}

func TestUnmuteRejectsChatOwnerAndAdmin(t *testing.T) {
	useRealLocales(t)
	wantText := i18n.MustNewTranslator("en").String("common_cannot_target_admin")

	for _, path := range []struct {
		name     string
		response string
		run      func(adminChatFixture, string) error
	}{
		{"command", "sendMessage", func(f adminChatFixture, target string) error {
			ctx := newModuleMessageContext(f.bot, f.chat, f.admin, "/unmute "+target)
			return mutesModule.unmute(f.bot, ctx)
		}},
		{"button", "answerCallbackQuery", func(f adminChatFixture, target string) error {
			data := encodeCallbackData("unrestrict", map[string]string{"a": "unmute", "u": target})
			ctx := newModuleCallbackContext(f.bot, f.chat, f.admin, data)
			return bansModule.unrestrictButtonHandler(f.bot, ctx)
		}},
	} {
		t.Run(path.name, func(t *testing.T) {
			for _, role := range []struct{ name, status, description string }{
				{"owner", "creator", "Bad Request: can't remove chat owner"},
				{"admin", "administrator", "Bad Request: user is an administrator of the chat"},
			} {
				t.Run(role.name, func(t *testing.T) {
					f := newAdminChatFixture(t)
					target := fmt.Sprint(f.member.Id)
					member := fmt.Sprintf(`{"status":%q,"user":{"id":%s,"is_bot":false,"first_name":"Target"},%s}`,
						role.status, target, fixtureAdminRights)
					f.addAdmins(member)
					f.client.membersByUser[target] = json.RawMessage(member)
					f.client.errors["restrictChatMember"] = &gotgbot.TelegramError{
						Method: "restrictChatMember", Code: 400, Description: role.description,
					}

					if err := path.run(f, target); err != ext.EndGroups {
						t.Errorf("unmute error = %v, want EndGroups", err)
					}
					for _, method := range []string{"restrictChatMember", "editMessageText"} {
						if calls := f.client.callsFor(method); len(calls) != 0 {
							t.Errorf("%s calls = %d, want none for a protected target", method, len(calls))
						}
					}
					assertParams(t, f.client.onlyCall(t, path.response), map[string]any{"text": wantText})
				})
			}
		})
	}
}

// A failed Telegram call is returned to the dispatcher. One case per call
// site: /mute, /tmute, /smute and /dmute restrict through the same call, and
// /dmute answers like /mute.
func TestMuteCommandsPropagateGotgbotRequestErrors(t *testing.T) {
	requestErr := errors.New("telegram request failed")
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Mute Chat"}
	admin := gotgbot.User{Id: 777000, FirstName: "Telegram"}
	target := gotgbot.User{Id: 42, FirstName: "Member"}

	for _, tt := range []struct {
		name   string
		method string
		text   string
		plain  bool // sent without replying to the target
		run    func(*gotgbot.Bot, *ext.Context) error
	}{
		{name: "mute restrict failure", method: "restrictChatMember", text: "/mute noisy", run: mutesModule.mute},
		{name: "mute get chat failure", method: "getChat", text: "/mute noisy", run: mutesModule.mute},
		{name: "mute send failure", method: "sendMessage", text: "/mute noisy", run: mutesModule.mute},
		{name: "temporary mute get chat failure", method: "getChat", text: "/tmute 1h noisy", run: mutesModule.tMute},
		{name: "temporary mute send failure", method: "sendMessage", text: "/tmute 1h noisy", run: mutesModule.tMute},
		{name: "delete mute delete failure", method: "deleteMessage", text: "/dmute cleanup", run: mutesModule.dMute},
		{name: "unmute chat lookup failure", method: "getChat", text: "/unmute 42", plain: true, run: mutesModule.unmute},
		{name: "unmute restrict failure", method: "restrictChatMember", text: "/unmute 42", plain: true, run: mutesModule.unmute},
		{name: "unmute send failure", method: "sendMessage", text: "/unmute 42", plain: true, run: mutesModule.unmute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			client.errors[tt.method] = requestErr
			ctx := newMuteReplyContext(bot, chat, admin, target, tt.text)
			if tt.plain {
				ctx = newModuleMessageContext(bot, chat, admin, tt.text)
			}

			if err := tt.run(bot, ctx); !errors.Is(err, requestErr) {
				t.Fatalf("%s returned error %v, want request error", tt.text, err)
			}
		})
	}
}
