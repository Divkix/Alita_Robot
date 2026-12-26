package modules

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers"
	"github.com/PaulSonOfLars/gotgbot/v2/ext/handlers/filters/callbackquery"
	"github.com/mojocn/base64Captcha"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/captcha"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/lang"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/enforce"
	"github.com/divkix/Alita_Robot/alita/i18n"
	chatsettings "github.com/divkix/Alita_Robot/alita/settings"
	"github.com/divkix/Alita_Robot/alita/utils/actionlog"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/error_handling"
	"github.com/divkix/Alita_Robot/alita/utils/extraction"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
	"github.com/divkix/Alita_Robot/alita/utils/opstate"
	"github.com/divkix/Alita_Robot/alita/utils/punishment"
	"github.com/divkix/Alita_Robot/alita/utils/tracing"
	"github.com/divkix/Alita_Robot/alita/utils/updatememo"
)

var captchaMemberRetryDelay = 300 * time.Millisecond

func isTransientMemberError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "user not found") || strings.Contains(s, "user_id_invalid") || strings.Contains(s, "participant_id_invalid")
}

var captchaModule = moduleStruct{moduleName: "Captcha"}

type fixedStringCaptchaDriver struct {
	*base64Captcha.DriverString
	content string
}

func (d *fixedStringCaptchaDriver) GenerateIdQuestionAnswer() (id, q, a string) {
	id = base64Captcha.RandomId()
	return id, d.content, d.content
}

type noopCaptchaStore struct{}

func (noopCaptchaStore) Set(id string, value string) error {
	return nil
}

func (noopCaptchaStore) Get(id string, clear bool) string {
	return ""
}

func (noopCaptchaStore) Verify(id, answer string, clear bool) bool {
	return false
}

func newMathImageCaptchaDriver(question string) *fixedStringCaptchaDriver {
	return &fixedStringCaptchaDriver{
		DriverString: base64Captcha.NewDriverString(
			80,
			240,
			0,
			0,
			len(question),
			question,
			nil,
			nil,
			[]string{},
		),
		content: question,
	}
}

func messageTypeToString(tr *i18n.Translator, messageType int) string {
	var key string
	switch messageType {
	case db.TEXT:
		key = "message_type_text"
	case db.STICKER:
		key = "message_type_sticker"
	case db.DOCUMENT:
		key = "message_type_document"
	case db.PHOTO:
		key = "message_type_photo"
	case db.AUDIO:
		key = "message_type_audio"
	case db.VOICE:
		key = "message_type_voice"
	case db.VIDEO:
		key = "message_type_video"
	case db.VIDEO_NOTE:
		key = "message_type_video_note"
	default:
		key = "message_type_unknown"
	}
	return tr.String(key)
}

const captchaRefreshCooldownS = 5

var (
	captchaLifecycleOnce sync.Once
	captchaLifecycleErr  error
	captchaLifecycleMu   sync.Mutex
	captchaLifecycleWG   sync.WaitGroup
	captchaLifecycleCtx  context.Context
	captchaLifecycleStop context.CancelFunc
	captchaLifecycleDone bool
	errCaptchaDisabled   = errors.New("captcha disabled")
	errCaptchaStopped    = errors.New("captcha lifecycle already stopped")
	// errCaptchaCannotRestrict means the bot may not mute the newcomer, so the
	// join gets the welcome instead of a challenge it could not enforce.
	errCaptchaCannotRestrict = errors.New("captcha skipped: bot cannot restrict members")
	// errCaptchaDeliverySkipped is returned only after a failed send has been
	// rolled back and the newcomer's permissions restored.
	errCaptchaDeliverySkipped = errors.New("captcha skipped: delivery failed and permissions restored")
)

// captchaRightsNoticeCooldown is how long a chat goes without a repeat of the
// notice that captcha needs the bot's "Ban users" right.
const captchaRightsNoticeCooldown = 6 * time.Hour

func captchaRightsNoticeKey(chatID int64) string {
	return opstate.Key("captcha:rightsNotice", chatID)
}

// claimCaptchaRightsNotice reports whether this call may send the missing-right
// notice in chatID, at most once per captchaRightsNoticeCooldown across
// replicas. A Redis error sends nothing: a missed notice comes back on a later
// join, a repeated one is noise.
func claimCaptchaRightsNotice(chatID int64) bool {
	// ClaimShared covers the Redis win and the Redis-absent local claim;
	// ClaimLocal means Redis errored, which this notice treats as lost. Its
	// local claim is dropped: kept, it would hold the notice back on this
	// replica for the whole cooldown after Redis recovers.
	handle, result := opstate.Acquire(captchaRightsNoticeKey(chatID), captchaRightsNoticeCooldown)
	if result == opstate.ClaimLocal {
		handle.Release()
	}
	return result == opstate.ClaimShared
}

// captchaBotCanRestrict reports whether the bot holds the right to mute
// members in chat, from the admin cache or one live lookup. It sends nothing.
// A failed lookup returns its error, so the caller can tell it from a missing
// right and still try the mute.
func captchaBotCanRestrict(bot *gotgbot.Bot, chat *gotgbot.Chat) (bool, error) {
	if found, member := cache.GetAdminCacheUser(chat.Id, bot.Id); found {
		return member.CanRestrictMembers, nil
	}
	member, err := chat.GetMember(bot, bot.Id, nil)
	if err != nil {
		return false, err
	}
	return member.MergeChatMember().CanRestrictMembers, nil
}

// isMissingRestrictRightError reports whether a restrictChatMember error means
// the bot lacks the right to restrict members.
func isMissingRestrictRightError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "not enough rights to restrict") ||
		strings.Contains(s, "CHAT_ADMIN_REQUIRED") ||
		strings.Contains(s, "need administrator rights")
}

// skipCaptchaWithoutRestrictRight tells the chat's admins, at most once per
// cooldown, that captcha cannot run until the bot gets the "Ban users" right,
// and returns errCaptchaCannotRestrict so the join falls through to the
// welcome.
func skipCaptchaWithoutRestrictRight(bot *gotgbot.Bot, ctx *ext.Context, cause error) error {
	chat := ctx.EffectiveChat
	log.Debugf("[Captcha] Bot cannot restrict members in chat %d, skipping captcha: %v", chat.Id, cause)
	if claimCaptchaRightsNotice(chat.Id) {
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		text := tr.String("captcha_bot_cannot_restrict")
		opts := &gotgbot.SendMessageOpts{ParseMode: formatting.HTML}
		if ctx.EffectiveMessage != nil {
			opts.MessageThreadId = ctx.EffectiveMessage.MessageThreadId
		}
		if _, err := helpers.SendMessageWithErrorHandling(bot, chat.Id, text, opts); err != nil {
			log.Warnf("[Captcha] Failed to send the missing-right notice in chat %d: %v", chat.Id, err)
		}
	}
	if cause == nil {
		return errCaptchaCannotRestrict
	}
	return fmt.Errorf("%w: %w", errCaptchaCannotRestrict, cause)
}

// StartCaptchaLifecycle restores persisted attempts and registers the cleanup workers.
func StartCaptchaLifecycle(bot *gotgbot.Bot) error {
	if bot == nil {
		return errors.New("captcha lifecycle requires a bot")
	}
	captchaLifecycleOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		captchaLifecycleMu.Lock()
		if captchaLifecycleDone {
			captchaLifecycleErr = errCaptchaStopped
			captchaLifecycleMu.Unlock()
			cancel()
			return
		}
		captchaLifecycleCtx = ctx
		captchaLifecycleStop = cancel
		captchaLifecycleMu.Unlock()

		captchaLifecycleErr = runOrphanedCaptchaRecovery(bot)
		if captchaLifecycleErr == nil {
			captchaLifecycleErr = recoverJoinRequestCaptchas(bot)
		}
		if captchaLifecycleErr == nil {
			registerCaptchaWorkers(bot)
		} else {
			StopCaptchaLifecycle()
		}
	})

	captchaLifecycleMu.Lock()
	defer captchaLifecycleMu.Unlock()
	if captchaLifecycleErr != nil {
		return captchaLifecycleErr
	}
	if captchaLifecycleDone {
		return errCaptchaStopped
	}
	return nil
}

func StopCaptchaLifecycle() {
	captchaLifecycleMu.Lock()
	captchaLifecycleDone = true
	stop := captchaLifecycleStop
	captchaLifecycleMu.Unlock()
	if stop != nil {
		stop()
	}
	captchaLifecycleWG.Wait()
}

func startCaptchaLifecycleTask(task func(context.Context)) bool {
	captchaLifecycleMu.Lock()
	if captchaLifecycleCtx == nil || captchaLifecycleDone {
		captchaLifecycleMu.Unlock()
		return false
	}
	ctx := captchaLifecycleCtx
	captchaLifecycleWG.Add(1)
	captchaLifecycleMu.Unlock()

	go func() {
		defer captchaLifecycleWG.Done()
		task(ctx)
	}()
	return true
}

func isPermanentUnmuteError(err error) bool {
	if err == nil {
		return false
	}
	errStr := strings.ToLower(err.Error())
	permanentErrors := []string{
		"user not found",
		"user_not_participant",
		"group chat was deactivated",
		"user is an administrator",
	}
	for _, pe := range permanentErrors {
		if strings.Contains(errStr, pe) {
			return true
		}
	}
	return false
}

func runOrphanedCaptchaRecovery(bot *gotgbot.Bot) error {
	log.Info("[CaptchaRecovery] Starting orphaned captcha recovery...")

	attempts, err := captcha.GetAllPendingCaptchaAttempts()
	if err != nil {
		return fmt.Errorf("load pending captcha attempts: %w", err)
	}

	if len(attempts) == 0 {
		log.Info("[CaptchaRecovery] No orphaned captchas found")
		return nil
	}

	log.Infof("[CaptchaRecovery] Found %d orphaned captcha attempts to process", len(attempts))

	var (
		expiredCount  int
		resumedCount  int
		releasedCount int
	)

	for _, attempt := range attempts {
		if attempt.MessageID <= 0 {
			released, _, err := settleCaptchaAttempt(bot, attempt, captchaReleased)
			if err != nil {
				log.Warnf("[CaptchaRecovery] Failed to release incomplete attempt %d: %v", attempt.ID, err)
			}
			if released {
				releasedCount++
			}
			continue
		}
		if time.Now().Before(attempt.ExpiresAt) {
			scheduleCaptchaTimeout(bot, attempt)
			resumedCount++
			continue
		}

		handled, err := expireCaptchaAttempt(bot, attempt)
		if err != nil {
			log.Warnf("[CaptchaRecovery] Failed to expire attempt %d; will retry: %v", attempt.ID, err)
		} else if handled {
			expiredCount++
		}
	}

	log.Infof("[CaptchaRecovery] Completed: %d expired, %d resumed, %d incomplete released", expiredCount, resumedCount, releasedCount)
	return nil
}

// secureIntn returns a cryptographically secure random integer in [0, max).
// If max <= 0, it returns 0. On persistent entropy failure it returns an error
// instead of falling back to a predictable PRNG.
func secureIntn(max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	const maxRetries = 10
	for i := 0; i < maxRetries; i++ {
		n, err := crand.Int(crand.Reader, big.NewInt(int64(max)))
		if err == nil {
			return int(n.Int64()), nil
		}
	}
	return 0, fmt.Errorf("secureIntn: exhausted retries for crypto/rand.Int (max=%d)", max)
}

func secureShuffleStrings(values []string) error {
	for i := len(values) - 1; i > 0; i-- {
		j, err := secureIntn(i + 1)
		if err != nil {
			return err
		}
		values[i], values[j] = values[j], values[i]
	}
	return nil
}

// viewPendingMessages lets admins list a user's stored messages with /captchapending.
func (moduleStruct) viewPendingMessages(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat

	if len(ctx.Args()) < 2 {
		text := tr.String("captcha_pending_usage")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	targetUserID := extraction.ExtractUser(bot, ctx)
	if targetUserID == 0 {
		text := tr.String("captcha_invalid_user")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	messages, err := captcha.GetStoredMessagesForUser(targetUserID, chat.Id)
	if err != nil || len(messages) == 0 {
		text := tr.String("captcha_no_pending_messages")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	var response strings.Builder
	headerText := tr.String("captcha_pending_messages_header")
	fmt.Fprintf(&response, headerText, targetUserID)

	for i, msg := range messages {
		typeText := tr.String("captcha_pending_message_type")
		fmt.Fprintf(&response, typeText, i+1, messageTypeToString(tr, msg.MessageType))
		if msg.Caption != "" {
			captionText := tr.String("captcha_pending_message_caption")
			fmt.Fprintf(&response, captionText, html.EscapeString(msg.Caption))
		}
		if msg.Content != "" && msg.MessageType == db.TEXT {
			preview := msg.Content
			if runes := []rune(preview); len(runes) > 100 {
				preview = string(runes[:100]) + "..."
			}
			contentText := tr.String("captcha_pending_message_content")
			fmt.Fprintf(&response, contentText, html.EscapeString(preview))
		}
		timeText := tr.String("captcha_pending_message_time")
		fmt.Fprintf(&response, timeText, msg.CreatedAt.Format("15:04:05"))
	}

	_, err = msg.Reply(bot, response.String(), formatting.Shtml())
	return err
}

// clearPendingMessages lets admins delete a user's stored messages with /captchaclear.
func (moduleStruct) clearPendingMessages(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat

	args := ctx.Args()[1:]
	if len(args) < 1 {
		text := tr.String("captcha_clear_usage")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	targetUserID := extraction.ExtractUser(bot, ctx)
	if targetUserID == 0 {
		text := tr.String("captcha_invalid_user")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	err := captcha.DeleteStoredMessagesForUser(targetUserID, chat.Id)
	if err != nil {
		log.Errorf("Failed to delete stored messages for user %d in chat %d: %v", targetUserID, chat.Id, err)
		text := tr.String("captcha_clear_failed")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	text := tr.String("captcha_clear_success", i18n.TranslationParams{"user_id": targetUserID})
	_, err = msg.Reply(bot, text, formatting.Shtml())
	return err
}

// captchaJoinNamespace is the callback namespace of the "Turn on captcha"
// button on the message the bot sends when it joins a group. The button
// carries no fields: it acts on the chat it was pressed in.
const captchaJoinNamespace = "captcha_on"

// captchaJoinOfferMarkup returns the "Turn on captcha" keyboard for the join
// message in chatID, or false when captcha is already on there or the button
// cannot be encoded. It reads the settings without creating a row.
func captchaJoinOfferMarkup(ctx *ext.Context, chatID int64, buttonText string) (gotgbot.InlineKeyboardMarkup, bool) {
	settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chatID)
	if err == nil && settings != nil && settings.Enabled {
		return gotgbot.InlineKeyboardMarkup{}, false
	}
	data, ok := mustCallbackData(captchaJoinNamespace, nil)
	if !ok {
		return gotgbot.InlineKeyboardMarkup{}, false
	}
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: [][]gotgbot.InlineKeyboardButton{{
		{Text: buttonText, CallbackData: data},
	}}}, true
}

// captchaJoinEnableCallback turns captcha on from the join message's button.
// It takes the same rights as /captcha on (the presser and the bot are admins
// of the chat) and the same write, answering every press in the chat's
// language.
func (moduleStruct) captchaJoinEnableCallback(bot *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok {
		return ext.EndGroups
	}
	if _, ok := decodeCallbackData(query.Data, captchaJoinNamespace); !ok || query.Message == nil {
		return answerInvalidCallback(bot, ctx, query)
	}
	chat := query.Message.GetChat()
	if chat.Type == "private" {
		return answerInvalidCallback(bot, ctx, query)
	}

	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	answer := func(key string) {
		text := tr.String(key)
		if _, err := query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text}); err != nil {
			log.Warnf("[Captcha] Failed to answer captcha button press in chat %d: %v", chat.Id, err)
		}
	}
	removeButton := func(confirmation string) {
		var err error
		if msg, ok := query.Message.(gotgbot.Message); ok && msg.Text != "" && confirmation != "" {
			_, _, err = msg.EditText(bot, &gotgbot.EditMessageTextOpts{Text: msg.Text + "\n\n" + confirmation})
		} else {
			_, _, err = query.Message.EditReplyMarkup(bot, &gotgbot.EditMessageReplyMarkupOpts{})
		}
		if err != nil {
			log.Debugf("[Captcha] Failed to remove the captcha button in chat %d: %v", chat.Id, err)
		}
	}

	if !chat_status.IsUserAdmin(bot, chat.Id, query.From.Id) {
		answer("connections_is_user_connected_user_not_admin")
		return ext.EndGroups
	}
	if !chat_status.IsUserAdmin(bot, chat.Id, bot.Id) {
		answer("connections_is_user_connected_bot_not_admin")
		return ext.EndGroups
	}

	settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
	if err != nil {
		answer("captcha_enable_failed")
		return err
	}
	if settings.Enabled {
		answer("captcha_join_already_enabled")
		removeButton("")
		return ext.EndGroups
	}
	if err := chatsettings.CaptchaEnabled.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, true); err != nil {
		answer("captcha_enable_failed")
		return err
	}
	answer("captcha_join_enabled")
	confirmation := tr.String("captcha_join_enabled")
	removeButton(confirmation)
	return ext.EndGroups
}

func (moduleStruct) captchaCommand(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat
	args := ctx.Args()[1:]

	if len(args) == 0 {
		settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
		if err != nil {
			log.Errorf("[Captcha] Failed to get settings for chat %d: %v", chat.Id, err)
			return ext.EndGroups
		}
		status := tr.String("captcha_status_disabled")
		if settings.Enabled {
			status = tr.String("captcha_status_enabled")
		}

		joinStatus := tr.String("captcha_status_disabled")
		if settings.JoinRequests {
			joinStatus = tr.String("captcha_status_enabled")
		}
		joinLine := tr.String("captcha_settings_join_requests", i18n.TranslationParams{"status": joinStatus})

		statusUsage := tr.String("captcha_status_usage")
		header := tr.String("captcha_settings_header")
		statusLine := tr.String("captcha_settings_status", i18n.TranslationParams{"s": status})
		modeLine := tr.String("captcha_settings_mode", i18n.TranslationParams{"s": settings.CaptchaMode})
		timeoutLine := tr.String("captcha_settings_timeout", i18n.TranslationParams{"d": settings.Timeout})
		actionLine := tr.String("captcha_settings_failure_action", i18n.TranslationParams{"s": settings.FailureAction})
		attemptsLine := tr.String("captcha_settings_max_attempts", i18n.TranslationParams{"d": settings.MaxAttempts})

		text := fmt.Sprintf(
			"%s\n%s\n%s\n%s\n%s\n%s\n%s\n\n%s",
			header, statusLine, joinLine, modeLine, timeoutLine, actionLine, attemptsLine, statusUsage,
		)

		_, err = msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	switch strings.ToLower(args[0]) {
	case "on", "enable", "yes":
		err := chatsettings.CaptchaEnabled.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, true)
		if err != nil {
			text := tr.String("captcha_enable_failed")
			if _, replyErr := msg.Reply(bot, text, nil); replyErr != nil {
				log.Warnf("[Captcha] Failed to send enable error message in chat %d: %v", chat.Id, replyErr)
			}
			return err
		}
		text := tr.String("captcha_enabled_success")
		_, err = msg.Reply(bot, text, formatting.Shtml())
		return err

	case "off", "disable", "no":
		err := chatsettings.CaptchaEnabled.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, false)
		if err != nil {
			text := tr.String("captcha_disable_failed")
			if _, replyErr := msg.Reply(bot, text, nil); replyErr != nil {
				log.Warnf("[Captcha] Failed to send disable error message in chat %d: %v", chat.Id, replyErr)
			}
			return err
		}
		text := tr.String("captcha_disabled_success")
		_, err = msg.Reply(bot, text, formatting.Shtml())
		return err

	default:
		text := tr.String("captcha_usage")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}
}

// disableCaptchaForChat settles every pending attempt as released and lifts
// the mutes left only as a scheduled unmute, by the same failure rule. The
// declaration invokes it after persisting captcha off; its error is only
// what retrying can fix, left to the unmute worker.
func disableCaptchaForChat(bot *gotgbot.Bot, chatID int64) error {
	attempts, err := captcha.GetCaptchaAttemptsForChat(chatID)
	if err != nil {
		return err
	}
	mutedUsers, err := captcha.GetMutedUsersForChat(chatID)
	if err != nil {
		return err
	}

	settled := make(map[int64]struct{}, len(attempts))
	var releaseErr error
	for _, attempt := range attempts {
		settled[attempt.UserID] = struct{}{}
		if _, _, err := settleCaptchaAttempt(bot, attempt, captchaReleased); err != nil {
			releaseErr = errors.Join(releaseErr, err)
		}
	}
	for _, user := range mutedUsers {
		if _, ok := settled[user.UserID]; ok {
			continue
		}
		// A 24-hour failure mute is a hold liftCaptchaMute keeps; with
		// captcha off it ends now.
		err := captcha.CreateMutedUser(user.UserID, chatID, time.Now())
		if err == nil {
			err = liftCaptchaMute(bot, chatID, user.UserID)
		}
		if err != nil {
			releaseErr = errors.Join(releaseErr, err)
		}
	}
	return releaseErr
}

// captchaJoinCommand controls PM verification of join requests independently of
// the regular captcha used after joining. Its timeout and challenge settings
// are shared with regular captcha, but failure always declines the request.
func (moduleStruct) captchaJoinCommand(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat
	reply := func(key string, params i18n.TranslationParams) error {
		text := tr.String(key, params)
		_, err := msg.Reply(bot, withGroupLine(tr, msg, chat, text), formatting.Shtml())
		return err
	}
	args := ctx.Args()[1:]
	if len(args) == 0 {
		settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
		if err != nil {
			_ = reply("captcha_internal_error", nil)
			return err
		}
		status := tr.String("captcha_status_disabled")
		if settings.JoinRequests {
			status = tr.String("captcha_status_enabled")
		}
		return reply("captcha_join_requests_current", i18n.TranslationParams{"status": status})
	}

	var enabled bool
	switch strings.ToLower(args[0]) {
	case "on", "enable", "yes":
		enabled = true
	case "off", "disable", "no":
		enabled = false
	default:
		return reply("captcha_join_requests_usage", nil)
	}
	if err := chatsettings.CaptchaJoinRequests.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, enabled); err != nil {
		_ = reply("captcha_internal_error", nil)
		return err
	}
	key := "captcha_join_requests_disabled"
	if enabled {
		key = "captcha_join_requests_enabled"
	}
	return reply(key, nil)
}

func (moduleStruct) captchaModeCommand(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat
	args := ctx.Args()[1:]

	if len(args) == 0 {
		text := tr.String("captcha_mode_specify")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	mode := strings.ToLower(args[0])
	if chatsettings.CaptchaMode.Validate(mode) != nil {
		text := tr.String("captcha_mode_invalid")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	err := chatsettings.CaptchaMode.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, mode)
	if err != nil {
		var text string
		if errors.Is(err, captcha.ErrInvalidCaptchaMode) {
			text = tr.String("captcha_invalid_mode_error")
		} else {
			text = tr.String("captcha_mode_failed")
		}
		if _, replyErr := msg.Reply(bot, text, formatting.Shtml()); replyErr != nil {
			log.Warnf("[Captcha] Failed to send mode error message in chat %d: %v", chat.Id, replyErr)
		}
		return err
	}

	modeDesc := tr.String("captcha_mode_math_desc")
	if mode == "text" {
		modeDesc = tr.String("captcha_mode_text_desc")
	}

	textTemplate := tr.String("captcha_mode_set_formatted")
	text := fmt.Sprintf(textTemplate, mode, modeDesc)
	_, err = msg.Reply(bot, text, formatting.Shtml())
	return err
}

func (moduleStruct) captchaTimeCommand(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat
	args := ctx.Args()[1:]

	if len(args) == 0 {
		text := tr.String("captcha_timeout_specify")
		_, err := msg.Reply(bot, text, nil)
		return err
	}

	timeout, err := strconv.Atoi(args[0])
	if err != nil || chatsettings.CaptchaTimeout.Validate(timeout) != nil {
		text := tr.String("captcha_timeout_invalid")
		_, err = msg.Reply(bot, text, nil)
		return err
	}

	err = chatsettings.CaptchaTimeout.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, timeout)
	if err != nil {
		var text string
		if errors.Is(err, captcha.ErrInvalidTimeout) {
			text = tr.String("captcha_timeout_range_error")
		} else {
			text = tr.String("captcha_timeout_failed")
		}
		if _, replyErr := msg.Reply(bot, text, formatting.Shtml()); replyErr != nil {
			log.Warnf("[Captcha] Failed to send timeout error message in chat %d: %v", chat.Id, replyErr)
		}
		return err
	}

	text := tr.String("captcha_timeout_set_success", i18n.TranslationParams{"d": timeout})
	_, err = msg.Reply(bot, text, formatting.Shtml())
	return err
}

func (moduleStruct) captchaActionCommand(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat
	args := ctx.Args()[1:]

	if len(args) == 0 {
		text := tr.String("captcha_action_specify")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	action := strings.ToLower(args[0])
	if chatsettings.CaptchaAction.Validate(action) != nil {
		text := tr.String("captcha_action_invalid")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	err := chatsettings.CaptchaAction.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, action)
	if err != nil {
		var text string
		if errors.Is(err, captcha.ErrInvalidFailureAction) {
			text = tr.String("captcha_invalid_action_error")
		} else {
			text = tr.String("captcha_action_failed")
		}
		if _, replyErr := msg.Reply(bot, text, formatting.Shtml()); replyErr != nil {
			log.Warnf("[Captcha] Failed to send action error message in chat %d: %v", chat.Id, replyErr)
		}
		return err
	}

	text := tr.String("captcha_action_set_success", i18n.TranslationParams{"s": action})
	_, err = msg.Reply(bot, text, formatting.Shtml())
	return err
}

func (moduleStruct) captchaMaxAttemptsCommand(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	chat := ctx.EffectiveChat
	args := ctx.Args()[1:]

	if len(args) == 0 {
		settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
		if err != nil {
			log.Errorf("[Captcha] Failed to get settings for chat %d: %v", chat.Id, err)
			return ext.EndGroups
		}
		text := tr.String("captcha_max_attempts_current", i18n.TranslationParams{"d": settings.MaxAttempts})
		_, err = msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	attempts, err := strconv.Atoi(args[0])
	if err != nil || chatsettings.CaptchaMaxAttempts.Validate(attempts) != nil {
		text := tr.String("captcha_max_attempts_invalid")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	if err := chatsettings.CaptchaMaxAttempts.Write(chatsettings.WriteContext{Context: tracing.UpdateContext(ctx), ChatID: chat.Id, Title: chat.Title, Bot: bot}, attempts); err != nil {
		log.Errorf("Failed to set captcha max attempts: %v", err)
		text := tr.String("captcha_internal_error")
		_, err := msg.Reply(bot, text, formatting.Shtml())
		return err
	}

	text := tr.String("captcha_max_attempts_set", i18n.TranslationParams{"d": attempts})
	_, err = msg.Reply(bot, text, formatting.Shtml())
	return err
}

// sampleMathOperands draws one question from operation's operand
// distribution. generateMathCaptcha uses it for the answer and again for
// every decoy, so the decoys are independent draws from the same
// distribution and cannot be spotted by their distance to the answer.
func sampleMathOperands(operation string) (a, b, answer int, err error) {
	switch operation {
	case "+":
		a0, err := secureIntn(50)
		if err != nil {
			return 0, 0, 0, err
		}
		b0, err := secureIntn(50)
		if err != nil {
			return 0, 0, 0, err
		}
		a = a0 + 1
		b = b0 + 1
		answer = a + b
	case "-":
		a0, err := secureIntn(50)
		if err != nil {
			return 0, 0, 0, err
		}
		a = a0 + 20
		// Keep the answer positive: b ends in [1, a-1], so a-b >= 1.
		bRaw, err := secureIntn(a - 1)
		if err != nil {
			return 0, 0, 0, err
		}
		b = bRaw + 1
		answer = a - b
	case "*":
		a0, err := secureIntn(12)
		if err != nil {
			return 0, 0, 0, err
		}
		b0, err := secureIntn(12)
		if err != nil {
			return 0, 0, 0, err
		}
		a = a0 + 1
		b = b0 + 1
		answer = a * b
	default:
		return 0, 0, 0, fmt.Errorf("unknown math operation %q", operation)
	}
	return a, b, answer, nil
}

func generateMathCaptcha() (string, string, []string, error) {
	opIdx, err := secureIntn(3)
	if err != nil {
		return "", "", nil, err
	}
	operations := []string{"+", "-", "*"}
	operation := operations[opIdx]

	a, b, answer, err := sampleMathOperands(operation)
	if err != nil {
		return "", "", nil, err
	}
	question := formatMathQuestion(a, b, operation)

	options := []string{strconv.Itoa(answer)}
	for len(options) < 4 {
		_, _, decoy, err := sampleMathOperands(operation)
		if err != nil {
			return "", "", nil, err
		}
		if decoy <= 0 {
			continue
		}
		decoyStr := strconv.Itoa(decoy)
		if !slices.Contains(options, decoyStr) {
			options = append(options, decoyStr)
		}
	}

	if err := secureShuffleStrings(options); err != nil {
		return "", "", nil, err
	}

	return question, strconv.Itoa(answer), options, nil
}

func formatMathQuestion(a, b int, operation string) string {
	operator := operation
	if operation == "*" {
		// Use ASCII x instead of the multiplication symbol to avoid missing glyphs
		// in some embedded captcha fonts.
		operator = "x"
	}
	return fmt.Sprintf("%d %s %d", a, operator, b)
}

func generateTextCaptcha() (string, []byte, []string, error) {
	store := base64Captcha.DefaultMemStore

	driver := base64Captcha.NewDriverString(
		80,
		160,
		0,
		2,
		4,
		"234567890abcdefghjkmnpqrstuvwxyz",
		nil,
		nil,
		[]string{},
	)

	captcha := base64Captcha.NewCaptcha(driver, store)

	id, b64s, answer, err := captcha.Generate()
	if err != nil {
		return "", nil, nil, err
	}
	_ = id

	if strings.HasPrefix(b64s, "data:image/") {
		parts := strings.Split(b64s, ",")
		if len(parts) > 1 {
			b64s = parts[1]
		}
	}

	imageBytes, err := base64.StdEncoding.DecodeString(b64s)
	if err != nil {
		return "", nil, nil, err
	}

	options := []string{answer}
	characters := "234567890abcdefghjkmnpqrstuvwxyz"
	for len(options) < 4 {
		decoy := ""
		for range len(answer) {
			idx, err := secureIntn(len(characters))
			if err != nil {
				return "", nil, nil, err
			}
			decoy += string(characters[idx])
		}
		if !slices.Contains(options, decoy) {
			options = append(options, decoy)
		}
	}

	if err := secureShuffleStrings(options); err != nil {
		return "", nil, nil, err
	}

	if !slices.Contains(options, answer) {
		log.Error("[Captcha] Generated text answer was missing from its options, regenerating")
		return generateTextCaptcha()
	}

	return answer, imageBytes, options, nil
}

func generateMathImageCaptcha() (string, []byte, []string, error) {
	question, answer, options, err := generateMathCaptcha()
	if err != nil {
		return "", nil, nil, err
	}

	// DriverString normally samples random characters from Source on Generate.
	// Wrap it so the rendered image always matches the computed math question.
	driver := newMathImageCaptchaDriver(question)

	captcha := base64Captcha.NewCaptcha(driver, noopCaptchaStore{})
	_, b64s, _, err := captcha.Generate()
	if err != nil {
		return "", nil, nil, err
	}

	if strings.HasPrefix(b64s, "data:image/") {
		parts := strings.Split(b64s, ",")
		if len(parts) > 1 {
			b64s = parts[1]
		}
	}
	imageBytes, err := base64.StdEncoding.DecodeString(b64s)
	if err != nil {
		return "", nil, nil, err
	}

	if !slices.Contains(options, answer) {
		log.Error("[Captcha] Generated math answer was missing from its options, regenerating")
		return generateMathImageCaptcha()
	}

	return answer, imageBytes, options, nil
}

// generateCaptchaChallenge draws a challenge in mode. If the image cannot be
// rendered it falls back to the text-only math question, as the first round
// always has.
func generateCaptchaChallenge(mode string) (question, answer string, imageBytes []byte, options []string, isImage bool, err error) {
	switch mode {
	case "math":
		answer, imageBytes, options, err = generateMathImageCaptcha()
		if err == nil && imageBytes != nil {
			return "", answer, imageBytes, options, true, nil
		}
		log.Errorf("Failed to generate math image captcha: %v", err)
	case "text":
		answer, imageBytes, options, err = generateTextCaptcha()
		if err == nil && imageBytes != nil {
			return "", answer, imageBytes, options, true, nil
		}
		log.Errorf("Failed to generate text captcha: %v", err)
	default:
		log.Errorf("Unknown captcha mode %q, falling back to math", mode)
	}
	question, answer, options, err = generateMathCaptcha()
	if err != nil {
		return "", "", nil, nil, false, fmt.Errorf("generate captcha: %w", err)
	}
	return question, answer, nil, options, false, nil
}

// buildCaptchaKeyboard lays out one row per option plus an optional refresh
// row. ok is false when any option cannot be encoded or the required answer
// is not among the options: the caller must not send a challenge that cannot
// be won. The payload carries no user id; the verify handler trusts only the
// pressing user and the stored attempt.
func buildCaptchaKeyboard(attemptID uint, refreshCount int, answer string, options []string, includeRefresh bool, refreshBtnText string) (keyboard gotgbot.InlineKeyboardMarkup, ok bool) {
	answerPresent := false
	for _, option := range options {
		data, encoded := mustCallbackData(
			"captcha_verify",
			map[string]string{
				"a": fmt.Sprint(attemptID),
				"r": fmt.Sprint(refreshCount),
				"s": option,
			},
		)
		if !encoded {
			log.WithFields(log.Fields{
				"attemptID": attemptID,
				"option":    option,
			}).Warn("[Captcha] Failed to encode verify button")
			return gotgbot.InlineKeyboardMarkup{}, false
		}
		if option == answer {
			answerPresent = true
		}
		keyboard.InlineKeyboard = append(keyboard.InlineKeyboard, []gotgbot.InlineKeyboardButton{{
			Text:         option,
			CallbackData: data,
		}})
	}
	if !answerPresent {
		log.WithField("attemptID", attemptID).Warn("[Captcha] Answer missing from captcha options")
		return gotgbot.InlineKeyboardMarkup{}, false
	}
	if includeRefresh {
		if data, encoded := mustCallbackData(
			"captcha_refresh",
			map[string]string{
				"a": fmt.Sprint(attemptID),
				"r": fmt.Sprint(refreshCount),
			},
		); encoded {
			keyboard.InlineKeyboard = append(keyboard.InlineKeyboard, []gotgbot.InlineKeyboardButton{{
				Text:         refreshBtnText,
				CallbackData: data,
			}})
		} else {
			log.WithField("attemptID", attemptID).Warn("[Captcha] Failed to encode refresh button, omitting")
		}
	}
	return keyboard, true
}

// SendCaptcha sends a captcha challenge to a new member.
// There is one pending attempt per (user, chat); creating a challenge replaces the old one.
// Delivery failure skips the challenge only after rollback succeeds; cleanup
// failures remain errors and retain the durable permission-restoration retry.
//
//nolint:gocyclo // The ordered mute/send/persist rollback state machine is intentionally cohesive.
func SendCaptcha(bot *gotgbot.Bot, ctx *ext.Context, userID int64, userName string) (err error) {
	if userID <= 0 || chat_status.IsSystemUser(userID) {
		return errCaptchaDisabled
	}
	if joinRequestCaptchaPassed(ctx.EffectiveChat.Id, userID) {
		return errCaptchaDisabled
	}
	var preAttempt *db.CaptchaAttempts
	muted := false
	defer func() {
		if r := recover(); r != nil {
			if preAttempt != nil {
				var rbErr error
				if muted {
					_, _, rbErr = settleCaptchaAttempt(bot, preAttempt, captchaReleased)
				} else {
					_, rbErr = captcha.DeleteCaptchaAttemptByIDAtomic(preAttempt.ID, userID, preAttempt.ChatID)
				}
				if rbErr != nil {
					log.Errorf("[Captcha] Failed to roll back attempt %d after panic: %v", preAttempt.ID, rbErr)
				}
			}
			err = fmt.Errorf("send captcha: %v", r)
		}
	}()
	chat := ctx.EffectiveChat
	settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
	if err != nil {
		log.Errorf("[Captcha][SendCaptcha] Failed to get settings for chat %d: %v", chat.Id, err)
		return err
	}

	if !settings.Enabled {
		return errCaptchaDisabled
	}

	// Check the mute right before any work: without it the challenge cannot be
	// enforced, and a failed join would also cost the newcomer the welcome.
	if canRestrict, rightErr := captchaBotCanRestrict(bot, chat); rightErr != nil {
		log.Debugf("[Captcha] Could not check the restrict right in chat %d, trying the mute: %v", chat.Id, rightErr)
	} else if !canRestrict {
		return skipCaptchaWithoutRestrictRight(bot, ctx, nil)
	}

	question, answer, imageBytes, options, isImage, err := generateCaptchaChallenge(settings.CaptchaMode)
	if err != nil {
		return err
	}

	userMember, err := bot.GetChatMemberWithContext(tracing.UpdateContext(ctx), chat.Id, userID, nil)
	if err != nil {
		if isTransientMemberError(err) && !error_handling.IsMissingChatMemberError(err) {
			time.Sleep(captchaMemberRetryDelay)
			userMember, err = bot.GetChatMemberWithContext(tracing.UpdateContext(ctx), chat.Id, userID, nil)
		}
		if error_handling.IsMissingChatMemberError(err) {
			return errors.Join(errCaptchaDisabled, err)
		}
		if err != nil {
			log.Errorf("Failed to validate user %d via Telegram API: %v", userID, err)
			return fmt.Errorf("user %d does not exist or is not accessible: %w", userID, err)
		}
	}
	// The admin cache can miss a fresh admin; Telegram refuses to mute one, so
	// greet them as if captcha were off.
	if s := userMember.GetStatus(); s == "administrator" || s == "creator" {
		return errCaptchaDisabled
	}

	validatedUser := userMember.GetUser()
	validatedUserName := userName
	if validatedUser.FirstName != "" {
		validatedUserName = validatedUser.FirstName
	}
	validatedUsername := validatedUser.Username

	if chat.Id == 0 || chat.Title == "" {
		log.Errorf("Invalid chat data: ID=%d, Title=%s", chat.Id, chat.Title)
		return fmt.Errorf("invalid chat data")
	}

	if err := user.EnsureUserInDb(userID, validatedUsername, validatedUserName); err != nil {
		log.Errorf("Failed to ensure user in database: %v", err)
		return err
	}
	if err := chats.EnsureChatInDb(chat.Id, chat.Title); err != nil {
		log.Errorf("Failed to ensure chat in database: %v", err)
		return err
	}

	// A joiner someone else restricted keeps that restriction: the hold
	// restores it when it ends, rather than lift it to the chat defaults. The
	// status is read again under the member lock, after any captcha lift in
	// flight, and only with no captcha hold, so a captcha mute is never kept.
	var keep func() *models.CaptchaKeptRestrictions
	if userMember.GetStatus() == "restricted" {
		keep = func() *models.CaptchaKeptRestrictions {
			current, readErr := bot.GetChatMemberWithContext(tracing.UpdateContext(ctx), chat.Id, userID, nil)
			if readErr != nil {
				log.Warnf("[Captcha] Could not read the restriction of user %d in chat %d; its challenge ends with the chat defaults: %v", userID, chat.Id, readErr)
				return nil
			}
			return keptRestrictionOf(current)
		}
	}
	preAttempt, err = captcha.CreateCaptchaAttemptPreMessageIfEnabled(userID, chat.Id, answer, settings.Timeout, keep)
	if err != nil || preAttempt == nil {
		if errors.Is(err, captcha.ErrCaptchaDisabled) {
			return errCaptchaDisabled
		}
		if err == nil {
			err = errors.New("captcha attempt was not created")
		}
		log.Errorf("Failed to pre-create captcha attempt: %v", err)
		return err
	}

	pending, err := muteForCaptcha(bot, chat, preAttempt)
	if err != nil {
		if _, delErr := captcha.DeleteCaptchaAttemptByIDAtomic(preAttempt.ID, userID, chat.Id); delErr != nil {
			log.Errorf("[Captcha] Failed to delete attempt %d after mute failure: %v", preAttempt.ID, delErr)
		} else if isMissingRestrictRightError(err) {
			// The admin cache said the bot could restrict: drop it so the
			// next join checks the right afresh.
			cache.InvalidateAdminCache(chat.Id)
			return skipCaptchaWithoutRestrictRight(bot, ctx, err)
		}
		return fmt.Errorf("mute user for captcha: %w", err)
	}
	if !pending {
		// A leave, or a newer join's challenge, ended this one first and owns
		// the member now.
		log.Debugf("[Captcha] Attempt %d for user %d in chat %d ended before its mute", preAttempt.ID, userID, chat.Id)
		return nil
	}
	muted = true

	includeRefresh := isImage && imageBytes != nil
	refreshBtnText := ""
	if includeRefresh {
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		refreshBtnText = tr.String("captcha_refresh_button")
	}
	keyboard, keyboardOK := buildCaptchaKeyboard(preAttempt.ID, preAttempt.RefreshCount, answer, options, includeRefresh, refreshBtnText)
	if !keyboardOK {
		log.Errorf("[Captcha] Could not build a winnable keyboard for attempt %d", preAttempt.ID)
		_, _, rollbackErr := settleCaptchaAttempt(bot, preAttempt, captchaReleased)
		return errors.Join(errors.New("captcha keyboard could not encode the answer"), rollbackErr)
	}

	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	var msgText string
	if isImage {
		if settings.CaptchaMode == "math" {
			text := tr.String("captcha_welcome_math_image", i18n.TranslationParams{
				"first":  formatting.MentionHtml(userID, userName),
				"number": settings.Timeout,
			})
			msgText = text
		} else {
			text := tr.String("captcha_welcome_text_image", i18n.TranslationParams{
				"first":  formatting.MentionHtml(userID, userName),
				"number": settings.Timeout,
			})
			msgText = text
		}
	} else {
		text := tr.String("captcha_welcome_math_text", i18n.TranslationParams{
			"first":    formatting.MentionHtml(userID, userName),
			"question": question,
			"number":   settings.Timeout,
		})
		msgText = text
	}

	var sent *gotgbot.Message

	if isImage && imageBytes != nil {
		sent, err = bot.SendPhoto(chat.Id, gotgbot.InputFileByReader("captcha.png", bytes.NewReader(imageBytes)), &gotgbot.SendPhotoOpts{
			Caption:     msgText,
			ParseMode:   formatting.HTML,
			ReplyMarkup: keyboard,
		})
	} else {
		sent, err = helpers.SendMessageWithErrorHandling(bot, chat.Id, msgText, &gotgbot.SendMessageOpts{
			ParseMode:   formatting.HTML,
			ReplyMarkup: keyboard,
		})
	}

	if err != nil || sent == nil || sent.MessageId <= 0 {
		if err == nil {
			err = errors.New("telegram returned no captcha message")
		}
		sendErr := fmt.Errorf("deliver captcha to user %d in chat %d: %w", userID, chat.Id, err)
		if _, _, rollbackErr := settleCaptchaAttempt(bot, preAttempt, captchaReleased); rollbackErr != nil {
			return errors.Join(sendErr, fmt.Errorf("roll back captcha for user %d in chat %d: %w", userID, chat.Id, rollbackErr))
		}
		log.WithContext(tracing.UpdateContext(ctx)).WithFields(log.Fields{
			"chat_id":   chat.Id,
			"user_id":   userID,
			"update_id": ctx.UpdateId,
		}).Warnf("[Captcha] Skipping challenge after delivery failed and permissions were restored: %v", err)
		return errors.Join(errCaptchaDeliverySkipped, sendErr)
	}

	err = captcha.UpdateCaptchaAttemptMessageID(preAttempt.ID, sent.MessageId)
	if err != nil {
		log.Errorf("Failed to set captcha attempt message ID: %v", err)
		_ = helpers.DeleteMessageWithErrorHandling(bot, chat.Id, sent.MessageId)
		_, _, rollbackErr := settleCaptchaAttempt(bot, preAttempt, captchaReleased)
		return errors.Join(err, rollbackErr)
	}

	preAttempt.MessageID = sent.MessageId
	if preAttempt.PreviousMessageID > 0 && preAttempt.PreviousMessageID != sent.MessageId {
		_ = helpers.DeleteMessageWithErrorHandling(bot, chat.Id, preAttempt.PreviousMessageID)
	}
	scheduleCaptchaTimeout(bot, preAttempt)

	return nil
}

// applyCaptchaFailureMute mutes request's target until unmuteAt for failing
// the captcha. It stores the unmute and restricts under the member lock, so
// no lift decided before it lands after it; if the mute fails, the row goes
// back to the claim's fallback unmute, for the release rule to keep or clear.
// When the member has no captcha hold left (the unmute worker already ran
// the claim's fallback unmute, and no newer challenge began), any restriction
// they have now is not the captcha's: the mute keeps it to restore, as a new
// challenge does.
func applyCaptchaFailureMute(ctx context.Context, bot *gotgbot.Bot, request punishment.Request, unmuteAt time.Time) (result punishment.Result, err error) {
	chatID, userID := request.ChatID, request.Target.ID
	err = captcha.WithMemberLock(userID, chatID, func(member captcha.MemberLock) error {
		held, err := member.Held()
		if err != nil {
			return err
		}
		if !held {
			var kept *models.CaptchaKeptRestrictions
			if current, readErr := bot.GetChatMemberWithContext(ctx, chatID, userID, nil); readErr != nil {
				log.Warnf("[Captcha] Could not read the restriction of user %d in chat %d; their failure mute ends with the chat defaults: %v", userID, chatID, readErr)
			} else {
				kept = keptRestrictionOf(current)
			}
			if err := member.Keep(kept); err != nil {
				return err
			}
		}
		if err := member.ScheduleUnmute(unmuteAt); err != nil {
			return fmt.Errorf("store automatic unmute: %w", err)
		}
		var applyErr error
		if result, applyErr = applyPunishment(ctx, bot, request); applyErr != nil {
			if err := member.ScheduleUnmute(time.Now()); err != nil {
				return errors.Join(applyErr, err)
			}
			return applyErr
		}
		return nil
	})
	return result, err
}

// muteForCaptcha mutes attempt's member under the member lock, and only while
// attempt is pending: an ending that claimed it first (a leave, or a newer
// join's challenge) owns the member, and its lift lands after this. So every
// captcha mute has an attempt or a scheduled unmute until it is lifted.
// pending is false, with nothing muted, when an ending came first.
func muteForCaptcha(bot *gotgbot.Bot, chat *gotgbot.Chat, attempt *db.CaptchaAttempts) (pending bool, err error) {
	err = captcha.WithMemberLock(attempt.UserID, chat.Id, func(member captcha.MemberLock) error {
		var lockErr error
		if pending, lockErr = member.AttemptPending(attempt.ID); lockErr != nil || !pending {
			return lockErr
		}
		_, lockErr = chat.RestrictMember(bot, attempt.UserID, punishment.MutedPermissions, nil)
		return lockErr
	})
	return pending, err
}

// scheduleCaptchaTimeout fails attempt at its deadline. A refresh keeps the
// deadline and arms no new timer, so this one stays in charge: it is stale
// only when the attempt is gone or its deadline changed, and it settles the
// attempt as stored when it fires, whose prompt is the current one. The sweep
// covers timers lost to a restart.
func scheduleCaptchaTimeout(bot *gotgbot.Bot, attempt *db.CaptchaAttempts) {
	delay := time.Until(attempt.ExpiresAt)
	if delay < 0 {
		delay = 0
	}
	// Compared at microseconds, the precision Postgres stores.
	capturedExpiresAt := attempt.ExpiresAt.Round(time.Microsecond)
	capturedID := attempt.ID
	startCaptchaLifecycleTask(func(ctx context.Context) {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
			defer error_handling.RecoverFromPanic("captchaTimeout", "captcha")
			fresh, err := captcha.GetCaptchaAttemptByID(capturedID)
			if err != nil {
				log.Errorf("[Captcha] Failed to read attempt %d at its deadline; the sweep retries: %v", capturedID, err)
				return
			}
			if fresh == nil || !fresh.ExpiresAt.Round(time.Microsecond).Equal(capturedExpiresAt) {
				log.Debugf("[Captcha] Stale timer for attempt %d ignored", capturedID)
				return
			}
			if _, err := expireCaptchaAttempt(bot, fresh); err != nil {
				log.Errorf("[Captcha] Failed to expire attempt %d: %v", capturedID, err)
			}
		case <-ctx.Done():
		}
	})
}

func expireCaptchaAttempt(bot *gotgbot.Bot, attempt *db.CaptchaAttempts) (bool, error) {
	outcome := captchaReleased
	// Approved-only, not IsProtectedForUpdate: every caller is a background
	// sweep or timer with no update context for the predicate's sender steps
	// and memo, and admins are captcha'd on join like anyone else.
	if !chat_status.IsApproved(bot, attempt.ChatID, attempt.UserID) {
		settings, err := chatsettings.ReadCaptcha(attempt.ChatID)
		if err != nil {
			return false, fmt.Errorf("load captcha settings for chat %d: %w", attempt.ChatID, err)
		}
		if settings.Enabled {
			outcome = captchaFailed(captchaFailedTimeout, settings.FailureAction)
		}
	}
	settled, _, err := settleCaptchaAttempt(bot, attempt, outcome)
	return settled, err
}

// Why a captcha failed, as the log channel entry names it.
const (
	captchaFailedTimeout      = "timeout"
	captchaFailedWrongAnswers = "wrong answers"
)

// reportCaptchaFailure posts the group notice of an applied failure action,
// which deletes itself after 30 seconds. The CAPTCHA_FAILED log entry is
// written by executeCaptchaFailureAction's enforce spec.
func reportCaptchaFailure(bot *gotgbot.Bot, chatID, userID int64, userName, action string, storedMsgCount int64) {
	tr := i18n.MustNewTranslator(lang.GetLanguage(&ext.Context{EffectiveChat: &gotgbot.Chat{Id: chatID}}))
	failureMsg := buildCaptchaFailureMessage(tr, action, userID, userName, storedMsgCount)
	sent, err := helpers.SendMessageWithErrorHandling(bot, chatID, failureMsg, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
	if err != nil {
		logJoinOperationError("Failed to send captcha failure message", err)
	}

	if sent != nil {
		time.AfterFunc(30*time.Second, func() {
			defer error_handling.RecoverFromPanic("captchaFailureMsgDelete", "captcha")
			_ = helpers.DeleteMessageWithErrorHandling(bot, chatID, sent.MessageId)
		})
	}
}

// captchaLogChat is the chat for a log entry when only its ID is at hand; the
// entry header takes its title from the chats table.
func captchaLogChat(chatID int64) *gotgbot.Chat {
	chat := &gotgbot.Chat{Id: chatID}
	if info, err := chats.GetChatBasicInfoCached(chatID); err == nil && info != nil {
		chat.Title = info.ChatName
	}
	return chat
}

func buildCaptchaFailureMessage(tr *i18n.Translator, action string, userID int64, userName string, storedMsgCount int64) string {
	var msgKey string
	switch action {
	case "ban":
		msgKey = "captcha_timeout_failure_banned"
	case "mute":
		msgKey = "captcha_timeout_failure_muted"
	default:
		msgKey = "captcha_timeout_failure_kicked"
	}

	template := tr.String(msgKey)
	msg := fmt.Sprintf(template, formatting.MentionHtml(userID, userName))

	if storedMsgCount > 0 {
		note := tr.String("captcha_timeout_stored_note")
		msg += "\n\n" + fmt.Sprintf(note, storedMsgCount)
	}

	return msg
}

// executeCaptchaFailureAction applies the chat's failure action and returns
// the log entry's Unban button (nil unless a ban was recorded). A mute gets no
// Telegram until_date: captcha's unmute worker lifts it after 24 hours. The
// failure has no update behind it — the timeout sweep and the wrong-answers
// settle both land here — so the spec runs on a bare chat context: the apply
// keeps its deliberate context.Background() and the log names the member,
// not a sender.
func executeCaptchaFailureAction(bot *gotgbot.Bot, chatID, userID int64, action, cause, userName string) (*gotgbot.InlineKeyboardMarkup, error) {
	mode, _ := chatsettings.PunishmentMode(action)
	mute := mode == punishment.Mute
	unmuteAt := time.Now().Add(24 * time.Hour)
	result, err := enforce.Automated(bot, &ext.Context{EffectiveChat: captchaLogChat(chatID)}, enforce.Spec{
		Request: punishment.Request{
			ChatID: chatID, Target: punishment.Target{ID: userID}, Mode: mode,
			Source: models.BanSourceCaptcha, Detail: cause,
		},
		// The failure paths exempt nobody here: the timeout sweep already
		// released approved members, and a wrong-answers failure punishes
		// them like anyone else.
		Exempt: enforce.NeverExempt,
		// A refusal is a failure too, as applyPunishment made it.
		Apply: func(applyCtx context.Context, applyBot *gotgbot.Bot, request punishment.Request) (punishment.Result, error) {
			if !mute {
				return applyPunishment(applyCtx, applyBot, request)
			}
			return applyCaptchaFailureMute(applyCtx, applyBot, request, unmuteAt)
		},
		Log: &enforce.LogSpec{
			Tag:  "CAPTCHA_FAILED",
			Name: userName,
			Fields: []actionlog.Field{
				{Name: "Action", Value: action},
				{Name: "Cause", Value: cause},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	if mute {
		log.Infof("User %d muted in chat %d, will be unmuted at %s", userID, chatID, unmuteAt.Format(time.RFC3339))
	}
	return result.LogMarkup, nil
}

// unmuteCaptchaUser releases a pending hold or an expired failure mute: both
// restore the group's defaults, as any lifted mute.
func unmuteCaptchaUser(bot *gotgbot.Bot, chatID, userID int64) error {
	_, err := punishment.Lift(context.Background(), bot, punishment.LiftRequest{
		ChatID: chatID, Target: punishment.Target{ID: userID}, Mode: punishment.Mute,
	})
	return err
}

// sendNextCaptchaRound challenges a member who cleared a non-final round. It
// sends a fresh challenge in the chat's mode, advances the attempt with a CAS
// on the stage and current prompt, and only then removes the old prompt. Any
// failure leaves the mute and the stored attempt untouched, so the member is
// neither let in nor punished by a lost race.
//
//nolint:gocyclo // The ordered generate/send/CAS/delete path is one state machine.
func sendNextCaptchaRound(bot *gotgbot.Bot, ctx *ext.Context, query *gotgbot.CallbackQuery, attempt *db.CaptchaAttempts, settings *db.CaptchaSettings) error {
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	respond := func(key string) error {
		_, err := query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String(key)})
		return err
	}

	question, answer, imageBytes, options, isImage, err := generateCaptchaChallenge(settings.CaptchaMode)
	if err != nil {
		return errors.Join(err, respond("captcha_failed_generate"))
	}

	includeRefresh := isImage && imageBytes != nil
	refreshBtnText := ""
	if includeRefresh {
		refreshBtnText = tr.String("captcha_refresh_button")
	}
	keyboard, keyboardOK := buildCaptchaKeyboard(attempt.ID, attempt.RefreshCount, answer, options, includeRefresh, refreshBtnText)
	if !keyboardOK {
		log.WithField("attemptID", attempt.ID).Error("[Captcha] Could not build a winnable keyboard for the next round")
		return respond("captcha_failed_generate")
	}

	remainingMinutes := int(time.Until(attempt.ExpiresAt).Minutes())
	if remainingMinutes < 0 {
		remainingMinutes = 0
	}
	mention := formatting.MentionHtml(attempt.UserID, query.From.FirstName)
	var msgText string
	if isImage {
		key := "captcha_welcome_math_image"
		if settings.CaptchaMode == "text" {
			key = "captcha_welcome_text_image"
		}
		msgText = tr.String(key, i18n.TranslationParams{"first": mention, "number": remainingMinutes})
	} else {
		msgText = tr.String("captcha_welcome_math_text", i18n.TranslationParams{
			"first": mention, "question": question, "number": remainingMinutes,
		})
	}

	var sent *gotgbot.Message
	if isImage && imageBytes != nil {
		sent, err = bot.SendPhoto(ctx.EffectiveChat.Id, gotgbot.InputFileByReader("captcha.png", bytes.NewReader(imageBytes)), &gotgbot.SendPhotoOpts{
			Caption:     msgText,
			ParseMode:   formatting.HTML,
			ReplyMarkup: keyboard,
		})
	} else {
		sent, err = helpers.SendMessageWithErrorHandling(bot, ctx.EffectiveChat.Id, msgText, &gotgbot.SendMessageOpts{
			ParseMode:   formatting.HTML,
			ReplyMarkup: keyboard,
		})
	}
	if err != nil || sent == nil || sent.MessageId <= 0 {
		if err == nil {
			err = errors.New("telegram returned no next captcha message")
		}
		if sent != nil && sent.MessageId > 0 {
			_ = helpers.DeleteMessageWithErrorHandling(bot, ctx.EffectiveChat.Id, sent.MessageId)
		}
		if answered := respond("captcha_failed_send"); answered != nil {
			return errors.Join(err, answered)
		}
		return err
	}

	advanced, advanceErr := captcha.AdvanceCaptchaAttemptStage(
		attempt.ID,
		attempt.Answer,
		attempt.MessageID,
		attempt.RefreshCount,
		attempt.Stage,
		answer,
		sent.MessageId,
	)
	if advanceErr != nil || advanced == nil {
		if advanceErr != nil {
			log.Errorf("[Captcha] Failed to advance attempt %d to the next round: %v", attempt.ID, advanceErr)
		}
		_ = helpers.DeleteMessageWithErrorHandling(bot, ctx.EffectiveChat.Id, sent.MessageId)
		key := "captcha_attempt_not_valid"
		if advanceErr != nil {
			key = "captcha_error_processing"
		}
		if answered := respond(key); answered != nil {
			return errors.Join(advanceErr, answered)
		}
		return advanceErr
	}

	if attempt.MessageID > 0 {
		_ = helpers.DeleteMessageWithErrorHandling(bot, ctx.EffectiveChat.Id, attempt.MessageID)
	}
	return respond("captcha_round_correct")
}

// captchaVerifyCallback decides a tap: a right answer advances a
// multi-round challenge, and the last right answer settles the attempt as
// passed, then confirms and welcomes the member; a wrong one counts and fails
// the attempt at the limit.
func (moduleStruct) captchaVerifyCallback(bot *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok {
		return ext.EndGroups
	}
	chat := ctx.EffectiveChat
	user := query.From

	attemptIDRaw := ""
	selectedAnswer := ""
	refreshCountRaw := "0"
	if decoded, ok := decodeCallbackData(query.Data, "captcha_verify"); ok {
		attemptIDRaw, _ = decoded.Field("a")
		selectedAnswer, _ = decoded.Field("s")
		if value, exists := decoded.Field("r"); exists {
			refreshCountRaw = value
		}
	}
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	if attemptIDRaw == "" || selectedAnswer == "" {
		_, err := query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_data")})
		return err
	}

	attemptID64, err := strconv.ParseUint(attemptIDRaw, 10, 64)
	if err != nil {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_attempt")})
		return err
	}
	expectedRefreshCount, err := strconv.Atoi(refreshCountRaw)
	if err != nil || expectedRefreshCount < 0 {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_data")})
		return err
	}

	// The pressing user owns the attempt; the payload's old user field is
	// deliberately ignored so a forwarded button cannot nominate a victim.
	attempt, err := captcha.GetCaptchaAttempt(user.Id, chat.Id)
	if err != nil || attempt == nil {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_expired_or_not_found")})
		return err
	}
	if attempt.ID != uint(attemptID64) {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_attempt_not_valid")})
		return err
	}
	// A button from an earlier round, refresh or delivery is dead even when
	// its answer string happened to survive.
	if query.Message == nil || query.Message.GetMessageId() != attempt.MessageID {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_attempt_not_valid")})
		return err
	}
	if attempt.RefreshCount != expectedRefreshCount {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_attempt_not_valid")})
		return err
	}

	settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
	if err != nil {
		log.Errorf("[Captcha] Failed to get settings for chat %d: %v", chat.Id, err)
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_error_processing")})
		return err
	}

	if selectedAnswer == attempt.Answer && attempt.Stage+1 < models.CaptchaRounds {
		return sendNextCaptchaRound(bot, ctx, query, attempt, settings)
	}

	if selectedAnswer == attempt.Answer {
		settled, _, settleErr := settleCaptchaAttempt(bot, attempt, captchaPassed(selectedAnswer, expectedRefreshCount, user.FirstName, settings.MaxAttempts))
		if !settled {
			tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
			text := tr.String("captcha_expired_or_not_found")
			_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
			return err
		}
		if settleErr != nil {
			log.Errorf("Failed to unmute user %d on verify: %v", user.Id, settleErr)
			tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
			text := tr.String("captcha_failed_verify")
			_, _ = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
			return settleErr
		}

		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		msgTemplate := tr.String("greetings_captcha_verified_success")
		successMsg := fmt.Sprintf(msgTemplate, formatting.MentionHtml(user.Id, user.FirstName))
		sent, _ := helpers.SendMessageWithErrorHandling(bot, chat.Id, successMsg, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})

		if sent != nil {
			time.AfterFunc(5*time.Second, func() {
				defer error_handling.RecoverFromPanic("captchaSuccessMsgDelete", "captcha")
				_ = helpers.DeleteMessageWithErrorHandling(bot, chat.Id, sent.MessageId)
			})
		}

		if err = SendWelcomeMessage(bot, ctx, user.Id, user.FirstName); err != nil {
			logJoinOperationError("Failed to send welcome message after captcha verification", err)
		}

		text := tr.String("captcha_verified_success_msg")
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
		return err

	} else {
		attempt, err = captcha.IncrementCaptchaAttempts(
			attempt.ID,
			user.Id,
			chat.Id,
			attempt.Answer,
			attempt.MessageID,
			attempt.RefreshCount,
		)
		if err != nil {
			tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
			key := "captcha_error_processing"
			if errors.Is(err, captcha.ErrNoActiveCaptcha) {
				key = "captcha_attempt_not_valid"
			}
			text := tr.String(key)
			_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
			return err
		}

		if attempt.Attempts >= settings.MaxAttempts {
			settled, applied, settleErr := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedWrongAnswers, settings.FailureAction))
			if !settled {
				return ext.EndGroups
			}
			if settleErr != nil {
				log.WithContext(tracing.UpdateContext(ctx)).Errorf("[Captcha] Failed to fail user %d after wrong answers: %v", user.Id, settleErr)
			}
			tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
			if !applied {
				text := tr.String("captcha_error_processing")
				_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
				return err
			}
			actionText := tr.String("captcha_action_kicked")
			switch settings.FailureAction {
			case "ban":
				actionText = tr.String("captcha_action_banned")
			case "mute":
				actionText = tr.String("captcha_action_muted")
			}
			text := tr.String("captcha_wrong_answer_final", i18n.TranslationParams{"s": actionText})
			_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{
				Text:      text,
				ShowAlert: true,
			})
			return err
		}

		remainingAttempts := settings.MaxAttempts - attempt.Attempts
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		text := tr.String("captcha_wrong_answer_remaining", i18n.TranslationParams{"d": remainingAttempts})
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{
			Text:      text,
			ShowAlert: true,
		})
		return err
	}
}

func (moduleStruct) captchaRefreshCallback(bot *gotgbot.Bot, ctx *ext.Context) error {
	query, ok := callbackQueryFromContext(ctx)
	if !ok {
		return ext.EndGroups
	}
	chat := ctx.EffectiveChat
	user := query.From

	attemptIDRaw := ""
	refreshCountRaw := "0"
	if decoded, ok := decodeCallbackData(query.Data, "captcha_refresh"); ok {
		attemptIDRaw, _ = decoded.Field("a")
		if value, exists := decoded.Field("r"); exists {
			refreshCountRaw = value
		}
	}
	tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
	if attemptIDRaw == "" {
		_, err := query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_refresh")})
		return err
	}

	attemptID64, err := strconv.ParseUint(attemptIDRaw, 10, 64)
	if err != nil {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_attempt")})
		return err
	}
	expectedRefreshCount, err := strconv.Atoi(refreshCountRaw)
	if err != nil || expectedRefreshCount < 0 {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_refresh")})
		return err
	}

	// One atomic claim per refresh window: the old check-then-set let two
	// concurrent refreshes both pass the cooldown check.
	cooldownKey := opstate.Key("captcha:refresh:cooldown", chat.Id, user.Id)
	if opstate.Claim(cooldownKey, time.Duration(captchaRefreshCooldownS)*time.Second) == opstate.ClaimLost {
		_, err := query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_wait_refresh")})
		return err
	}

	attempt, err := captcha.GetCaptchaAttempt(user.Id, chat.Id)
	if err != nil || attempt == nil {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_expired_or_not_found")})
		return err
	}
	if attempt.ID != uint(attemptID64) {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_attempt_not_valid")})
		return err
	}
	if query.Message == nil || query.Message.GetMessageId() != attempt.MessageID {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_refresh")})
		return err
	}
	if attempt.RefreshCount != expectedRefreshCount {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_invalid_refresh")})
		return err
	}

	if attempt.RefreshCount >= models.CaptchaMaxRefreshes {
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_refresh_limit_reached")})
		return err
	}

	oldMessageID := attempt.MessageID

	settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
	if err != nil {
		log.Errorf("[Captcha] Failed to get settings for chat %d: %v", chat.Id, err)
	}

	var newAnswer string
	var imageBytes []byte
	var options []string
	var genErr error
	if settings != nil && settings.CaptchaMode == "text" {
		newAnswer, imageBytes, options, genErr = generateTextCaptcha()
	} else {
		newAnswer, imageBytes, options, genErr = generateMathImageCaptcha()
	}
	if genErr != nil || imageBytes == nil {
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		text := tr.String("captcha_failed_generate")
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
		return err
	}

	refreshBtnText := tr.String("captcha_refresh_button")
	// Refresh keeps the attempt's stage and attempts; only the prompt and
	// answer change, so the member replays the same round.
	keyboard, keyboardOK := buildCaptchaKeyboard(attempt.ID, attempt.RefreshCount+1, newAnswer, options, true, refreshBtnText)
	if !keyboardOK {
		log.WithField("attemptID", attempt.ID).Error("[Captcha] Could not build a winnable keyboard for the refreshed challenge")
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: tr.String("captcha_failed_generate")})
		return err
	}

	remainingMinutes := int(time.Until(attempt.ExpiresAt).Minutes())
	if remainingMinutes < 0 {
		remainingMinutes = 0
	}
	var caption string
	if settings != nil && settings.CaptchaMode == "text" {
		template := tr.String("captcha_welcome_text_detailed")
		caption = fmt.Sprintf(
			template,
			formatting.MentionHtml(user.Id, user.FirstName), remainingMinutes,
		)
	} else {
		template := tr.String("captcha_welcome_math_detailed")
		caption = fmt.Sprintf(
			template,
			formatting.MentionHtml(user.Id, user.FirstName), remainingMinutes,
		)
	}

	sent, sendErr := bot.SendPhoto(chat.Id, gotgbot.InputFileByReader("captcha.png", bytes.NewReader(imageBytes)), &gotgbot.SendPhotoOpts{
		Caption:     caption,
		ParseMode:   formatting.HTML,
		ReplyMarkup: keyboard,
	})
	if sendErr != nil || sent == nil || sent.MessageId <= 0 {
		if sendErr == nil {
			sendErr = errors.New("telegram returned no refreshed captcha message")
		}
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		text := tr.String("captcha_failed_send")
		if _, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text}); err != nil {
			return errors.Join(sendErr, err)
		}
		return sendErr
	}

	updated, err := captcha.UpdateCaptchaAttemptOnRefreshByID(
		attempt.ID,
		attempt.Answer,
		attempt.MessageID,
		attempt.RefreshCount,
		newAnswer,
		sent.MessageId,
	)
	if err != nil || updated == nil {
		if err != nil {
			log.Errorf("Failed to update captcha attempt on refresh: %v", err)
		}
		_ = helpers.DeleteMessageWithErrorHandling(bot, chat.Id, sent.MessageId)
		tr := i18n.MustNewTranslator(lang.GetLanguage(ctx))
		key := "captcha_internal_update_error"
		if err == nil {
			key = "captcha_invalid_refresh"
		}
		text := tr.String(key)
		_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
		return err
	}

	if oldMessageID > 0 {
		if err := helpers.DeleteMessageWithErrorHandling(bot, chat.Id, oldMessageID); err != nil {
			log.Warnf("[CaptchaRefresh] Failed to delete old message %d in chat %d: %v", oldMessageID, chat.Id, err)
		}
	}

	tr = i18n.MustNewTranslator(lang.GetLanguage(ctx))
	text := tr.String("captcha_refresh_success")
	_, err = query.Answer(bot, &gotgbot.AnswerCallbackQueryOpts{Text: text})
	return err
}

type captchaAttemptMemoKey struct{ chatID, userID int64 }

type captchaAttemptResult struct {
	attempt *models.CaptchaAttempts
	err     error
}

// captchaAttemptForUpdate is captcha.GetCaptchaAttempt memoised for the
// current update, so the pending-message watcher and aispam share one query.
// Attempts are created only from join events, which carry no text for aispam
// to check, so the result cannot go stale between the two.
func captchaAttemptForUpdate(ctx *ext.Context, userID, chatID int64) (*models.CaptchaAttempts, error) {
	r := updatememo.Get(updatememo.From(ctx), captchaAttemptMemoKey{chatID, userID}, func() captchaAttemptResult {
		attempt, err := captcha.GetCaptchaAttempt(userID, chatID)
		return captchaAttemptResult{attempt, err}
	})
	return r.attempt, r.err
}

// handlePendingCaptchaMessage runs in dispatcher group -10, stores pending users' message
// types, text, file IDs and captions, and deletes the originals rather than replaying them.
// Join and leave notices are not the member's messages: they go on to the
// later groups (users tracker, membership intake, clean-service) untouched.
func (moduleStruct) handlePendingCaptchaMessage(bot *gotgbot.Bot, ctx *ext.Context) error {
	msg := ctx.EffectiveMessage
	chat := ctx.EffectiveChat
	user := chat_status.RequireUser(bot, ctx)
	if user == nil || isJoinOrLeaveNotice(msg) {
		return ext.ContinueGroups
	}

	if chat.Type != "group" && chat.Type != "supergroup" {
		return ext.ContinueGroups
	}

	// On lookup error fall through to the checks below, so a cache or DB
	// failure cannot weaken enforcement.
	settings, err := chatsettings.ReadCaptchaContext(tracing.UpdateContext(ctx), chat.Id)
	if err != nil {
		log.Errorf("[Captcha] Failed to get settings for chat %d: %v", chat.Id, err)
	} else if settings != nil && !settings.Enabled {
		return ext.ContinueGroups
	}

	// No unexpired attempt in the chat means the per-user lookup below cannot
	// find one either. On error fall through, as for the settings lookup.
	if pending, err := captcha.HasPendingCaptchaAttemptsContext(tracing.UpdateContext(ctx), chat.Id); err == nil && !pending {
		return ext.ContinueGroups
	}

	if chat_status.IsProtectedForUpdate(bot, ctx, chat.Id, user.Id) {
		return ext.ContinueGroups
	}

	attempt, err := captchaAttemptForUpdate(ctx, user.Id, chat.Id)
	if err != nil {
		log.Errorf("Failed to check captcha attempt for user %d: %v", user.Id, err)
		return ext.ContinueGroups
	}

	if attempt == nil {
		return ext.ContinueGroups
	}

	var messageType int
	var content, fileID, caption string

	switch {
	case msg.Text != "":
		messageType = db.TEXT
		content = msg.Text
	case msg.Sticker != nil:
		messageType = db.STICKER
		fileID = msg.Sticker.FileId
	case msg.Document != nil:
		messageType = db.DOCUMENT
		fileID = msg.Document.FileId
		caption = msg.Caption
	case msg.Photo != nil:
		messageType = db.PHOTO
		if len(msg.Photo) > 0 {
			fileID = msg.Photo[len(msg.Photo)-1].FileId
		}
		caption = msg.Caption
	case msg.Audio != nil:
		messageType = db.AUDIO
		fileID = msg.Audio.FileId
		caption = msg.Caption
	case msg.Voice != nil:
		messageType = db.VOICE
		fileID = msg.Voice.FileId
		caption = msg.Caption
	case msg.Video != nil:
		messageType = db.VIDEO
		fileID = msg.Video.FileId
		caption = msg.Caption
	case msg.VideoNote != nil:
		messageType = db.VIDEO_NOTE
		fileID = msg.VideoNote.FileId
	default:
		messageType = db.TEXT
		content = "[Unsupported message type]"
	}

	err = captcha.StoreMessageForCaptcha(user.Id, chat.Id, attempt.ID, messageType, content, fileID, caption)
	if err != nil {
		log.Errorf("Failed to store message for user %d with pending captcha: %v", user.Id, err)
	}

	_ = helpers.DeleteMessageWithErrorHandling(bot, chat.Id, msg.MessageId)

	return ext.EndGroups
}

func cleanupExpiredCaptchaAttempts(ctx context.Context, bot *gotgbot.Bot) error {
	defer error_handling.RecoverFromPanic("CaptchaCleanupExpiredAttempts", "captcha")

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	attempts, err := captcha.GetExpiredCaptchaAttempts()
	if err != nil {
		return err
	}

	if len(attempts) == 0 {
		return nil
	}
	if bot == nil {
		return errors.New("captcha cleanup has no bot")
	}

	log.Infof("[CaptchaCleanup] Processing %d expired captcha attempts", len(attempts))

	var cleanupErr error
	for _, attempt := range attempts {
		select {
		case <-ctx.Done():
			log.Warn("[CaptchaCleanup] Cleanup cancelled due to timeout")
			return ctx.Err()
		default:
		}

		if attempt.MessageID <= 0 {
			_, _, err = settleCaptchaAttempt(bot, attempt, captchaReleased)
		} else {
			_, err = expireCaptchaAttempt(bot, attempt)
		}
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	return cleanupErr
}

func runCaptchaCleanupTick(baseCtx context.Context, bot *gotgbot.Bot) error {
	ctx, cancel := context.WithTimeout(baseCtx, 2*time.Minute)
	defer cancel()
	return errors.Join(cleanupExpiredCaptchaAttempts(ctx, bot), cleanupExpiredJoinRequestCaptchas(ctx, bot))
}

// unmuteExpiredCaptchaUsers lifts every due scheduled unmute through
// liftCaptchaMute, which decides under the member lock: a member whose new
// challenge or 24-hour mute started since keeps the mute, and a lift decided
// before that mute cannot land after it. It stops when ctx ends, so a
// shutdown does not wait on the rest of the batch.
func unmuteExpiredCaptchaUsers(ctx context.Context, bot *gotgbot.Bot) {
	if bot == nil {
		return
	}

	users, err := captcha.GetUsersToUnmute()
	if err != nil {
		log.Errorf("[CaptchaUnmute] Failed to get users to unmute: %v", err)
		return
	}

	if len(users) == 0 {
		return
	}

	log.Infof("[CaptchaUnmute] Processing %d users to unmute", len(users))

	for _, user := range users {
		if ctx.Err() != nil {
			return
		}
		if err := liftCaptchaMute(bot, user.ChatID, user.UserID); err != nil {
			log.Warnf("[CaptchaUnmute] Failed to unmute user %d in chat %d (will retry): %v",
				user.UserID, user.ChatID, err)
			continue
		}
		log.Debugf("[CaptchaUnmute] Settled the scheduled unmute of user %d in chat %d", user.UserID, user.ChatID)
	}
}

// registerCaptchaWorkers registers the expired-attempt cleanup and the unmute
// sweep as jobs; registering again (a lifecycle restart) does nothing.
func registerCaptchaWorkers(bot *gotgbot.Bot) {
	jobs.Register("captchaCleanup", 5*time.Minute, func(ctx context.Context) error {
		return runCaptchaCleanupTick(ctx, bot)
	})
	jobs.Register("captchaUnmute", 5*time.Minute, func(ctx context.Context) error {
		unmuteExpiredCaptchaUsers(ctx, bot)
		return nil
	})
}

func LoadCaptcha(dispatcher *ext.Dispatcher) {
	dispatcher.AddHandlerToGroup(handlers.NewMessage(nil, captchaModule.handlePendingCaptchaMessage), -10)

	for _, cfg := range []struct {
		name    string
		handler func(*gotgbot.Bot, *ext.Context) error
		setting *chatsettings.Declaration
	}{
		{"captcha", captchaModule.captchaCommand, chatsettings.CaptchaEnabled},
		{"captchamode", captchaModule.captchaModeCommand, chatsettings.CaptchaMode},
		{"captchajoin", captchaModule.captchaJoinCommand, chatsettings.CaptchaJoinRequests},
		{"captchatime", captchaModule.captchaTimeCommand, chatsettings.CaptchaTimeout},
		{"captchaaction", captchaModule.captchaActionCommand, chatsettings.CaptchaAction},
		{"captchamaxattempts", captchaModule.captchaMaxAttemptsCommand, chatsettings.CaptchaMaxAttempts},
		{"captchapending", captchaModule.viewPendingMessages, nil},
		{"captchaclear", captchaModule.clearPendingMessages, nil},
	} {
		desc := helpers.CommandDescriptor{
			Name:           cfg.name,
			PMGroupArg:     helpers.PMGroupArgOwn,
			RequiredChecks: []helpers.Check{helpers.RequireConnectedAdmin(helpers.BotAdminNotRequired)},
		}
		if cfg.setting != nil {
			desc.RequiredChecks = declaredSettingChecks(cfg.setting)
		}
		helpers.WrapCommand(dispatcher, desc, pipelineHandler(cfg.handler))
	}

	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("captcha_verify"), captchaModule.captchaVerifyCallback))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("captcha_refresh"), captchaModule.captchaRefreshCallback))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix(captchaJoinNamespace+"|"), captchaModule.captchaJoinEnableCallback))
	dispatcher.AddHandler(handlers.NewCallback(callbackquery.Prefix("joincaptcha|"), captchaModule.joinCaptchaCallback))
}

func init() {
	chatsettings.AttachCaptchaRelease(disableCaptchaForChat)
	RegisterLegacyModule("Captcha", 220, LoadCaptcha)
}

// captchaStoredSummaryParams fills captcha_stored_messages_summary by name and,
// under "0".."2", in the order of the "%s %d %s" verbs the locales use: the
// positional fallback does not know "types" and would leave the verbs raw.
func captchaStoredSummaryParams(mention string, count int, types string) i18n.TranslationParams {
	return i18n.TranslationParams{
		"user": mention, "count": count, "types": types,
		"0": mention, "1": count, "2": types,
	}
}
