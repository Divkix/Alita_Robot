package modules

import (
	"fmt"
	"strings"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	"github.com/divkix/Alita_Robot/alita/db/pins"
	"github.com/divkix/Alita_Robot/alita/i18n"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
)

func TestUnpinWithoutReplyUnpinsLatestMessage(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/unpin")
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.unpin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("unpin() error = %v, want EndGroups", err)
	}
	assertParams(t, client.onlyCall(t, "unpinChatMessage"), map[string]any{"chat_id": chat.Id})
	if calls := client.callsFor("sendMessage"); len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want 1", len(calls))
	}
}

func TestUnpinReplyUsesReplyMessageID(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/unpin")
	ctx.EffectiveMessage.ReplyToMessage = &gotgbot.Message{
		MessageId: 77,
		Date:      1,
		Chat:      chat,
		Text:      "not pinned",
	}
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.unpin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("unpin() error = %v, want EndGroups", err)
	}
	calls := client.callsFor("unpinChatMessage")
	if len(calls) != 1 {
		t.Fatalf("unpinChatMessage calls = %d, want 1", len(calls))
	}
	assertParams(t, calls[0], map[string]any{"chat_id": chat.Id})
	if got, ok := calls[0].Params["message_id"].(*int64); !ok || got == nil || *got != int64(77) {
		t.Fatalf("unpinChatMessage message_id = %#v, want pointer to 77", calls[0].Params["message_id"])
	}
	if calls := client.callsFor("sendMessage"); len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want 1", len(calls))
	}
}

func TestUnpinAllSendsConfirmationButtons(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/unpinall")
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.unpinAll(cmdCtx); err != ext.EndGroups {
		t.Fatalf("unpinAll() error = %v, want EndGroups", err)
	}
	calls := client.callsFor("sendMessage")
	if len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want 1", len(calls))
	}
	if calls[0].Params["reply_markup"] == nil {
		t.Fatal("unpinAll confirmation did not include reply_markup")
	}
}

func TestUnpinAllCallbackExecutesAndCancels(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	yesData := encodeCallbackData("unpinallbtn", map[string]string{"a": "yes"})
	yesCtx := newModuleCallbackContext(bot, chat, user, yesData)
	if err := pinsModule.unpinallCallback(bot, yesCtx); err != ext.EndGroups {
		t.Fatalf("unpinallCallback yes error = %v, want EndGroups", err)
	}
	assertParams(t, client.onlyCall(t, "unpinAllChatMessages"), map[string]any{"chat_id": chat.Id})

	noCtx := newModuleCallbackContext(bot, chat, user, encodeCallbackData("unpinallbtn", map[string]string{"a": "no"}))
	if err := pinsModule.unpinallCallback(bot, noCtx); err != ext.EndGroups {
		t.Fatalf("unpinallCallback no error = %v, want EndGroups", err)
	}
	if calls := client.callsFor("editMessageText"); len(calls) != 2 {
		t.Fatalf("editMessageText calls = %d, want 2", len(calls))
	}
}

func TestUnpinAllCallbackRejectsInvalidAction(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleCallbackContext(bot, chat, user, "unpinallbtn(maybe)")
	if err := pinsModule.unpinallCallback(bot, ctx); err != ext.EndGroups {
		t.Fatalf("unpinallCallback invalid error = %v, want EndGroups", err)
	}
	if calls := client.callsFor("answerCallbackQuery"); len(calls) != 1 {
		t.Fatalf("answerCallbackQuery calls = %d, want invalid callback answer", len(calls))
	}
}

func TestPinReplyPinsMessageWithNotificationOption(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/pin loud")
	ctx.EffectiveMessage.ReplyToMessage = &gotgbot.Message{
		MessageId: 88,
		Date:      1,
		Chat:      chat,
		Text:      "pin me",
	}
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.pin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("pin() error = %v, want EndGroups", err)
	}
	assertParams(t, client.onlyCall(t, "pinChatMessage"), map[string]any{"chat_id": chat.Id, "message_id": 88})
}

func TestPinWithoutReplyAsksForReply(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/pin")
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.pin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("pin() error = %v, want EndGroups", err)
	}
	if calls := client.callsFor("pinChatMessage"); len(calls) != 0 {
		t.Fatalf("pinChatMessage calls = %d, want 0 without reply", len(calls))
	}
	if calls := client.callsFor("sendMessage"); len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want 1", len(calls))
	}
}

func TestPermaPinValidationBranches(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	missingCtx := newModuleMessageContext(bot, chat, user, "/permapin")
	cmdCtx, err := helpers.BuildCommandContext(bot, missingCtx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.permaPin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("permaPin missing error = %v, want EndGroups", err)
	}

	unsupportedCtx := newModuleMessageContext(bot, chat, user, "/permapin")
	unsupportedCtx.EffectiveMessage.ReplyToMessage = &gotgbot.Message{
		MessageId: 44,
		Date:      1,
		Chat:      chat,
	}
	cmdCtx2, err := helpers.BuildCommandContext(bot, unsupportedCtx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.permaPin(cmdCtx2); err != ext.EndGroups {
		t.Fatalf("permaPin unsupported error = %v, want EndGroups", err)
	}

	if calls := client.callsFor("sendMessage"); len(calls) != 2 {
		t.Fatalf("sendMessage calls = %d, want validation replies", len(calls))
	}
	if calls := client.callsFor("pinChatMessage"); len(calls) != 0 {
		t.Fatalf("pinChatMessage calls = %d, want none for validation branches", len(calls))
	}
}

func TestPermaPinSendsNewMessageThenPinsIt(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/permapin keep {first} pinned [Docs](buttonurl://https://example.com)")
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.permaPin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("permaPin() error = %v, want EndGroups", err)
	}
	sendCalls := client.callsFor("sendMessage")
	if len(sendCalls) != 2 {
		t.Fatalf("sendMessage calls = %d, want pin message and confirmation", len(sendCalls))
	}
	// Permapin has no fillings: {first} stays as typed, and the button code
	// becomes a button.
	if got := sendCalls[0].Params["text"]; got != "keep {first} pinned" {
		t.Fatalf("permapin text = %#v, want the text as typed", got)
	}
	markup, ok := sendCalls[0].Params["reply_markup"].(*gotgbot.InlineKeyboardMarkup)
	if !ok || len(markup.InlineKeyboard) != 1 || markup.InlineKeyboard[0][0].Url != "https://example.com" {
		t.Fatalf("permapin reply_markup = %#v, want the Docs button", sendCalls[0].Params["reply_markup"])
	}
	assertParams(t, client.onlyCall(t, "pinChatMessage"), map[string]any{"chat_id": chat.Id, "message_id": 9001})
}

func TestPinnedCommandLinksLatestPinnedMessage(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin
	client.chatsByID[fmt.Sprint(chat.Id)] = []byte(fmt.Sprintf(
		`{"id":%d,"type":"supergroup","title":"Pin Chat","pinned_message":{"message_id":77,"date":1,"chat":{"id":%d,"type":"supergroup","title":"Pin Chat"},"text":"pinned"}}`,
		chat.Id, chat.Id,
	))

	ctx := newModuleMessageContext(bot, chat, user, "/pinned")
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.pinned(cmdCtx); err != ext.EndGroups {
		t.Fatalf("pinned() error = %v, want EndGroups", err)
	}
	calls := client.callsFor("sendMessage")
	if len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want pinned link reply", len(calls))
	}
	if calls[0].Params["reply_markup"] == nil {
		t.Fatal("pinned reply did not include link button markup")
	}
}

func TestPinnedCommandReportsMissingPinnedMessage(t *testing.T) {
	f := newAdminChatFixture(t)
	client, bot, chat, user := f.client, f.bot, f.chat, f.admin

	ctx := newModuleMessageContext(bot, chat, user, "/pinned")
	cmdCtx, err := helpers.BuildCommandContext(bot, ctx)
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.pinned(cmdCtx); err != ext.EndGroups {
		t.Fatalf("pinned() error = %v, want EndGroups for missing pinned message reply", err)
	}
	if calls := client.callsFor("sendMessage"); len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want missing pinned message reply", len(calls))
	}
}

func TestPinSettingStatusEscapesChatTitle(t *testing.T) {
	useRealLocales(t)
	for _, tc := range []struct {
		name    string
		handler func(*gotgbot.Bot, *ext.Context) error
	}{
		{name: "antichannelpin", handler: pinsModule.antichannelpin},
		{name: "cleanlinked", handler: pinsModule.cleanlinked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAdminChatFixture(t)
			chat := f.chat
			chat.Title = "A <B> & C"
			ctx := newModuleMessageContext(f.bot, chat, f.admin, "/"+tc.name)
			if err := tc.handler(f.bot, ctx); err != ext.EndGroups {
				t.Fatalf("%s() error = %v, want EndGroups", tc.name, err)
			}
			text := fmt.Sprint(f.client.onlyCall(t, "sendMessage").Params["text"])
			if !strings.Contains(text, "A &lt;B&gt; &amp; C") {
				t.Fatalf("%s status = %q, want the chat title HTML-escaped", tc.name, text)
			}
		})
	}
}

func TestCheckPinnedDeletesOrUnpinsLinkedChannelMessages(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	cleanChat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Pin Chat"}
	user := gotgbot.User{Id: 42, FirstName: "Member"}
	if err := pins.SetCleanLinked(cleanChat.Id, true); err != nil {
		t.Fatalf("SetCleanLinked() error = %v", err)
	}
	cleanCtx := newModuleMessageContext(bot, cleanChat, user, "linked message")
	if err := pinsModule.checkPinned(bot, cleanCtx); err != ext.ContinueGroups {
		t.Fatalf("checkPinned clean error = %v, want ContinueGroups", err)
	}
	assertParams(t, client.onlyCall(t, "deleteMessage"), map[string]any{"chat_id": cleanChat.Id, "message_id": cleanCtx.EffectiveMessage.MessageId})

	unpinChat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Pin Chat"}
	if err := pins.SetAntiChannelPin(unpinChat.Id, true); err != nil {
		t.Fatalf("SetAntiChannelPin() error = %v", err)
	}
	unpinCtx := newModuleMessageContext(bot, unpinChat, user, "linked message")
	if err := pinsModule.checkPinned(bot, unpinCtx); err != ext.ContinueGroups {
		t.Fatalf("checkPinned unpin error = %v, want ContinueGroups", err)
	}
	unpin := client.onlyCall(t, "unpinChatMessage")
	assertParams(t, unpin, map[string]any{"chat_id": unpinChat.Id})
	if got, ok := unpin.Params["message_id"].(*int64); !ok || got == nil || *got != unpinCtx.EffectiveMessage.MessageId {
		t.Fatalf("unpinChatMessage message_id = %#v, want the linked message %d", unpin.Params["message_id"], unpinCtx.EffectiveMessage.MessageId)
	}

	noopChat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Pin Chat"}
	noopCtx := newModuleMessageContext(bot, noopChat, user, "linked message")
	if err := pinsModule.checkPinned(bot, noopCtx); err != ext.ContinueGroups {
		t.Fatalf("checkPinned noop error = %v, want ContinueGroups", err)
	}
	if calls := client.callsFor("deleteMessage"); len(calls) != 1 {
		t.Fatalf("deleteMessage calls = %d, want unchanged after noop", len(calls))
	}
	if calls := client.callsFor("unpinChatMessage"); len(calls) != 1 {
		t.Fatalf("unpinChatMessage calls = %d, want unchanged after noop", len(calls))
	}
}

func TestPinByAnonymousAdminSendsOnlyTheProofKeyboard(t *testing.T) {
	useRealLocales(t)
	f := newAdminChatFixture(t)
	c := newAnonAdminCommandContext(t, f, "/pin")

	if helpers.RunChecks(c, pinDesc.RequiredChecks) {
		t.Fatal("RunChecks() = true, want the anonymous admin held for proof")
	}
	calls := f.client.callsFor("sendMessage")
	if len(calls) != 1 {
		t.Fatalf("sendMessage calls = %d, want only the proof keyboard", len(calls))
	}
	if calls[0].Params["reply_markup"] == nil {
		t.Fatalf("sendMessage = %#v, want the proof keyboard", calls[0].Params)
	}
	refusal, _ := i18n.MustNewTranslator("en").GetString("chat_status_pin_user_error")
	if text, _ := calls[0].Params["text"].(string); refusal != "" && strings.Contains(text, refusal) {
		t.Fatalf("sendMessage text = %q, want no pin refusal", text)
	}
}
