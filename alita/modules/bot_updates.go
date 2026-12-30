package modules

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/callbackquery"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db/lang"
	"github.com/divkix/Alita_Robot/alita/i18n"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/error_handling"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
	"github.com/divkix/Alita_Robot/alita/utils/opstate"
)

// function used to get status of bot when it joined a group and send a message to the group
// also send a message to MESSAGE_DUMP telling that it joined a group
// botJoinedGroup handles bot addition to new groups.
// Sends welcome message and ensures the group is a supergroup before staying.
func botJoinedGroup(b *gotgbot.Bot, ctx *ext.Context) error {
	chat := ctx.EffectiveChat

	// Channel direct messages require a topic ID, which a join update does not provide.
	if chat.IsDirectMessages {
		return nil
	}

	// don't log if it's a private chat
	if chat.Type == "private" {
		return ext.EndGroups
	}

	// check if group is supergroup or not
	// if not a supergroup, send a message and leave it
	if chat.Type == "group" || chat.Type == "channel" {
		if chat.Type == "group" {
			tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
			text := tr.String("bot_updates_need_supergroup")
			convertInstr := tr.String("bot_updates_convert_instruction")
			convertHowto := tr.String("bot_updates_convert_howto")
			_, err := b.SendMessage(
				chat.Id,
				fmt.Sprint(
					text,
					"\n\n",
					convertInstr,
					convertHowto,
					"https://telegra.ph/Convert-group-to-Supergroup-07-29",
				),
				formatting.Shtml(),
			)
			if err != nil {
				return err
			}
		}

		_, err := b.LeaveChat(chat.Id, nil)
		if err != nil {
			return err
		}

		return ext.EndGroups
	}

	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))

	// used to check if bot was added as admin or not
	msgAdmin := ""
	if !chat_status.IsBotAdmin(b, ctx, chat) {
		msgAdmin = tr.String("bot_updates_make_me_admin")
	}

	// send a message to group itself
	thanksText := tr.String("bot_updates_thanks_for_adding")
	creatorsPlug := tr.String("bot_updates_creators_plug")
	// Offer captcha with a button; it stays off until an admin presses it.
	var opts *gotgbot.SendMessageOpts
	buttonText := tr.String("captcha_join_enable_button")
	if markup, ok := captchaJoinOfferMarkup(ctx, chat.Id, buttonText); ok {
		opts = &gotgbot.SendMessageOpts{ReplyMarkup: markup}
	}
	_, err := b.SendMessage(
		chat.Id,
		fmt.Sprint(thanksText, creatorsPlug, msgAdmin),
		opts,
	)
	if err != nil {
		return err
	}

	return ext.ContinueGroups
}

// adminCacheAutoUpdate automatically refreshes admin cache when admin status changes.
// Reloads admin permissions cache if it's not already available.
func adminCacheAutoUpdate(b *gotgbot.Bot, ctx *ext.Context) error {
	chat := ctx.EffectiveChat
	if chat == nil {
		return ext.ContinueGroups
	}

	// Always invalidate and reload on admin status updates to avoid stale
	// permission decisions from outdated cache entries.
	cache.InvalidateAdminCache(chat.Id)
	cache.LoadAdminCache(b, chat.Id)
	log.Info(fmt.Sprintf("Reloaded admin cache for %d (%s)", chat.Id, chat.Title))

	return ext.ContinueGroups
}

// verifyAnonymousAdmin handles callback verification for anonymous admins.
// When an anonymous admin presses the verify button, this function:
// 1. Verifies they are actually an admin in the chat
// 2. Retrieves the original command from cache
// 3. Executes the appropriate command handler with restored context
func verifyAnonymousAdmin(b *gotgbot.Bot, ctx *ext.Context) error {
	defer error_handling.RecoverFromPanic("bot_updates", "verifyAnonymousAdmin")

	query, ok := callbackQueryFromContext(ctx)
	if !ok {
		return ext.EndGroups
	}
	qmsg := query.Message
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	if qmsg == nil {
		return answerInvalidCallback(b, ctx, query)
	}

	chatIDRaw := ""
	msgIDRaw := ""
	if decoded, ok := decodeCallbackData(query.Data, "anon_admin"); ok {
		chatIDRaw, _ = decoded.Field("c")
		msgIDRaw, _ = decoded.Field("m")
	}
	if chatIDRaw == "" || msgIDRaw == "" {
		log.Warnf("[BotUpdates] Invalid callback data format: %s", query.Data)
		return answerInvalidCallback(b, ctx, query)
	}
	chatId, err := strconv.ParseInt(chatIDRaw, 10, 64)
	if err != nil {
		log.Warnf("[BotUpdates] Invalid callback chat ID: %s (%s)", query.Data, chatIDRaw)
		return answerInvalidCallback(b, ctx, query)
	}
	msgId, err := strconv.ParseInt(msgIDRaw, 10, 64)
	if err != nil {
		log.Warnf("[BotUpdates] Invalid callback message ID: %s (%s)", query.Data, msgIDRaw)
		return answerInvalidCallback(b, ctx, query)
	}
	// The button is always sent as a reply to the command, so it lives in the command's chat.
	// Refuse a mismatch before any side effect: checks would run against chatId while the
	// command acts on ctx.EffectiveChat.
	if qmsg.GetChat().Id != chatId {
		log.Warnf("[BotUpdates] Callback chat %d does not match encoded chat %d", qmsg.GetChat().Id, chatId)
		return answerInvalidCallback(b, ctx, query)
	}

	// if non-admins try to press it
	// using this func because it's the only one that can be called by taking chatId from callback query
	if !chat_status.IsUserAdmin(b, chatId, query.From.Id) {
		text := tr.String("bot_updates_need_admin")
		_, err := query.Answer(b,
			&gotgbot.AnswerCallbackQueryOpts{
				Text: text,
			},
		)
		if err != nil {
			return err
		}
		return ext.EndGroups
	}

	msg, errCache := getAnonAdminCache(chatId, msgId)

	if errCache != nil {
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		expiredText := tr.String("bot_updates_button_expired")
		_, _, err := qmsg.EditText(b, &gotgbot.EditMessageTextOpts{Text: expiredText})
		if err != nil {
			return err
		}
		return ext.EndGroups
	}

	if msg == nil {
		log.WithFields(log.Fields{
			"chatId": chatId,
			"msgId":  msgId,
		}).Error("getAnonAdminCache: nil message from cache")
		return ext.EndGroups
	}

	_, err = qmsg.Delete(b, nil)
	if err != nil {
		return err
	}
	// Stop the button's loading spinner; a failed answer must not cancel the confirmed command.
	if _, err := query.Answer(b, nil); err != nil {
		log.Error(err)
	}

	ctx.EffectiveMessage = msg            // set the message to the message that was originally used when command was given
	ctx.EffectiveMessage.SenderChat = nil // make senderChat nil to avoid chat_status.isAnonAdmin to mistaken user for GroupAnonymousBot
	// Replay as the original message update: chat_status reads the chat from ctx.Update,
	// so clearing only CallbackQuery would leave the replayed command without a chat.
	ctx.Update = &gotgbot.Update{UpdateId: ctx.UpdateId, Message: msg}
	fromCopy := query.From
	ctx.EffectiveUser = &fromCopy
	ctx.EffectiveSender = &gotgbot.Sender{User: &fromCopy, ChatId: chatId}
	// Extract the command from Text or Caption (caption commands would panic on empty Text)
	text := msg.Text
	if text == "" {
		text = msg.Caption
	}
	if len(text) == 0 || text[0] != '/' {
		return ext.EndGroups
	}
	parts := strings.SplitN(text, " ", 2)
	command := strings.SplitN(parts[0][1:], "@", 2)[0]
	chat_status.SetConfirmedAnonymousAdmin(ctx, chatId, query.From.Id)

	if err := helpers.RunCommand(b, ctx, command); err != nil {
		return ext.EndGroups
	}
	return ext.EndGroups
}

// getAnonAdminCache retrieves cached message data for anonymous admin verification.
// Returns the original message context stored during anonymous admin command execution.
func getAnonAdminCache(chatId, msgId int64) (*gotgbot.Message, error) {
	msg, err := opstate.Peek[gotgbot.Message](chat_status.AnonAdminCacheKey(chatId, msgId))
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("anonymous admin cache miss")
	}
	return msg, nil
}

// LoadBotUpdates registers bot event handlers for group management.
// Sets up handlers for bot joins, admin updates, and anonymous admin verification.
func LoadBotUpdates(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandlerToGroup(handlers.NewMyChatMember(
		chat_status.ExtractAdminUpdateStatusChange, adminCacheAutoUpdate,
	), -2)
	dispatcher.AddHandlerToGroup(
		handlers.NewMyChatMember(
			func(u *gotgbot.ChatMemberUpdated) bool {
				wasMember, isMember := chat_status.ExtractJoinLeftStatusChange(u)
				return !wasMember && isMember
			},
			botJoinedGroup,
		),
		-1, // process before the default command group (after the group -2 admin-cache refresh)
	)

	dispatcher.AddHandler(
		handlers.NewChatMember(
			chat_status.ExtractAdminUpdateStatusChange,
			adminCacheAutoUpdate,
		),
	)

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("anon_admin"), verifyAnonymousAdmin))
}

func init() {
	RegisterLegacyModule("BotUpdates", -10, LoadBotUpdates, RegisterLegacyModuleOptions{NoHelp: true})
}
