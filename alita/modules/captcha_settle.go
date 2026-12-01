package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/captcha"
	"github.com/divkix/Alita_Robot/alita/db/lang"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/enforce"
	"github.com/divkix/Alita_Robot/alita/i18n"
	"github.com/divkix/Alita_Robot/alita/utils/actionlog"
	"github.com/divkix/Alita_Robot/alita/utils/chat_status"
	"github.com/divkix/Alita_Robot/alita/utils/error_handling"
	"github.com/divkix/Alita_Robot/alita/utils/formatting"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
	"github.com/divkix/Alita_Robot/alita/utils/punishment"
	"github.com/divkix/Alita_Robot/alita/utils/ratelimit"
)

// captchaEnding is the kind of a captchaOutcome.
type captchaEnding int

const (
	captchaEndReleased captchaEnding = iota + 1
	captchaEndPassed
	captchaEndFailed
	captchaEndLeft
)

// captchaOutcome is how a captcha attempt ended.
type captchaOutcome struct {
	ending captchaEnding
	// A pass claims only with answer on the prompt the member saw, at
	// refreshCount; its log entry and summary name the member and count the
	// attempts out of maxAttempts.
	answer       string
	refreshCount int
	name         string
	maxAttempts  int
	// A failure applies action, the chat's failure action, for cause.
	cause  string
	action string
}

// captchaReleased lets the member in without a verdict: approved, captcha
// turned off, the challenge could not be delivered, or found unsent after a
// restart.
var captchaReleased = captchaOutcome{ending: captchaEndReleased}

// captchaPassed is a tap on answer, the right one, by the member called name.
func captchaPassed(answer string, refreshCount int, name string, maxAttempts int) captchaOutcome {
	return captchaOutcome{ending: captchaEndPassed, answer: answer, refreshCount: refreshCount, name: name, maxAttempts: maxAttempts}
}

// captchaFailed is running out of time or attempts (cause), punished with
// the chat's failure action.
func captchaFailed(cause, action string) captchaOutcome {
	return captchaOutcome{ending: captchaEndFailed, cause: cause, action: action}
}

// captchaLeft is the member being banned: the pending challenge ends with no
// unmute, since lifting a mute could undo the ban, and every scheduled unmute
// of theirs is cleared for the same reason.
var captchaLeft = captchaOutcome{ending: captchaEndLeft}

// settleMemberCaptcha ends the pending challenge of userID in chatID, if any,
// with outcome; err is a failed lookup or settleCaptchaAttempt's err.
func settleMemberCaptcha(bot *gotgbot.Bot, chatID, userID int64, outcome captchaOutcome) error {
	attempt, err := captcha.GetCaptchaAttemptIncludingExpired(userID, chatID)
	if err == nil && attempt != nil {
		_, _, err = settleCaptchaAttempt(bot, attempt, outcome)
	}
	return err
}

// endCaptchaOnLeave ends userID's challenge in chatID when they leave at
// leftAt; banned is a leave by ban. err is a failed lookup or
// settleCaptchaAttempt's err.
//
// Only a challenge created before leftAt is ended. Updates are handled
// concurrently, so the leave can be handled after a rejoin has started a new
// challenge, which this leave must not end. A challenge created in the same
// second as the leave is left to its deadline, whose failure finds the member
// gone.
//
// Any other leave releases the challenge and lifts its mute. Telegram keeps a
// restriction after a leave, and the challenge's restrict can even land after
// the member left, so "nobody to unmute" does not hold. The member's other
// scheduled unmutes stay for the unmute worker.
func endCaptchaOnLeave(bot *gotgbot.Bot, chatID, userID int64, leftAt time.Time, banned bool) error {
	attempt, err := captcha.GetCaptchaAttemptIncludingExpired(userID, chatID)
	if err == nil && attempt != nil && attempt.CreatedAt.Before(leftAt) {
		outcome := captchaReleased
		if banned {
			outcome = captchaLeft
		}
		_, _, err = settleCaptchaAttempt(bot, attempt, outcome)
	}
	if banned {
		err = errors.Join(err, captcha.DeleteMutedUser(userID, chatID))
	}
	return err
}

// settleCaptchaAttempt ends attempt with outcome, in one order for every
// outcome: claim the attempt, deal with the mute, clear or keep the scheduled
// unmute, remove the prompt, report. settled is false when another ending
// already claimed the attempt; then nothing else happens. applied is a failure
// action that happened, so the member can be told which. err is work left to
// retry: the scheduled unmute it kept for the unmute worker. A failure action
// Telegram refused is logged here, not returned, since nothing retries it.
func settleCaptchaAttempt(bot *gotgbot.Bot, attempt *db.CaptchaAttempts, outcome captchaOutcome) (settled, applied bool, err error) {
	// The claim deletes the attempt with its stored messages and, unless the
	// member was banned, schedules a fallback unmute in one transaction, so a
	// crash right after it cannot leave the member muted. Reports read the stored
	// messages before.
	var stored []*models.StoredMessages
	var storedCount int64
	claimed := false
	switch outcome.ending {
	case captchaEndPassed:
		var storedErr error
		if stored, storedErr = captcha.GetStoredMessagesForAttempt(attempt.ID); storedErr != nil {
			log.Warnf("[Captcha] Failed to read stored messages for attempt %d: %v", attempt.ID, storedErr)
		}
		claimed, err = captcha.CompleteCaptchaAttemptAtomic(attempt.ID, attempt.UserID, attempt.ChatID, outcome.answer, attempt.MessageID, outcome.refreshCount)
	case captchaEndFailed:
		storedCount, _ = captcha.CountStoredMessagesForAttempt(attempt.ID)
		claimed, err = captcha.ReleaseCaptchaAttemptAtomic(attempt.ID, attempt.UserID, attempt.ChatID)
	case captchaEndLeft:
		claimed, err = captcha.DeleteCaptchaAttemptByIDAtomic(attempt.ID, attempt.UserID, attempt.ChatID)
	default:
		claimed, err = captcha.ReleaseCaptchaAttemptAtomic(attempt.ID, attempt.UserID, attempt.ChatID)
	}
	if err != nil || !claimed {
		return false, false, err
	}
	var name string
	switch outcome.ending {
	case captchaEndFailed:
		name, applied, err = failCaptchaMember(bot, attempt, outcome)
	case captchaEndLeft:
		// Banned: an unmute could undo the ban, and the claim scheduled nothing.
	default:
		err = liftCaptchaMute(bot, attempt.ChatID, attempt.UserID)
	}
	if attempt.MessageID > 0 {
		_ = helpers.DeleteMessageWithErrorHandling(bot, attempt.ChatID, attempt.MessageID)
	}
	switch {
	// A member still held has not passed.
	case outcome.ending == captchaEndPassed && err == nil:
		reportCaptchaPass(bot, attempt, outcome, stored)
	case applied:
		reportCaptchaFailure(bot, attempt.ChatID, attempt.UserID, name, outcome.action, storedCount)
	}
	return true, applied, err
}

// failCaptchaMember applies outcome's failure action to the claimed
// attempt's member and clears or keeps the scheduled unmute: a 24-hour mute
// keeps it as its timer, a kick or ban clears it, and an action that fails
// lifts the mute as for a release. A member who is gone, or whom someone else
// banned, gets nothing: a kick would lift that ban. A member who left while
// held ("restricted", not a member) keeps the restriction in Telegram, so
// their mute is lifted. name is the member's first name for the report.
func failCaptchaMember(bot *gotgbot.Bot, attempt *db.CaptchaAttempts, outcome captchaOutcome) (name string, applied bool, err error) {
	chatID, userID := attempt.ChatID, attempt.UserID
	name = "User"
	member, memberErr := bot.GetChatMember(chatID, userID, nil)
	if memberErr == nil && member.GetUser().FirstName != "" {
		name = member.GetUser().FirstName
	}
	if memberErr == nil && member.GetStatus() == "restricted" && !chat_status.IsMember(member) {
		log.Debugf("[Captcha] User %d left chat %d while held; skipping %s", userID, chatID, outcome.action)
		return name, false, liftCaptchaMute(bot, chatID, userID)
	}
	if error_handling.IsMissingChatMemberError(memberErr) || (memberErr == nil && (member.GetStatus() == "left" || member.GetStatus() == "kicked")) {
		log.Debugf("[Captcha] User %d is no longer a member of chat %d; skipping %s", userID, chatID, outcome.action)
		return name, false, captcha.DeleteMutedUser(userID, chatID)
	}
	if _, err = executeCaptchaFailureAction(bot, chatID, userID, outcome.action, outcome.cause, name); err != nil {
		log.WithFields(log.Fields{"chat_id": chatID, "user_id": userID, "action": outcome.action, "cause": outcome.cause}).
			Warnf("[Captcha] Failure action refused; lifting the mute as for a release: %v", err)
		if outcome.action == "kick" {
			_, _ = enforce.Automated(bot, &ext.Context{EffectiveChat: captchaLogChat(chatID)}, enforce.Spec{
				Request: punishment.Request{ChatID: chatID, Target: punishment.Target{ID: userID}, Mode: punishment.Kick},
				Exempt:  enforce.NeverExempt,
			})
		}
		return name, false, liftCaptchaMute(bot, chatID, userID)
	}
	if outcome.action == "mute" {
		return name, true, nil
	}
	return name, true, captcha.DeleteMutedUser(userID, chatID)
}

// reportCaptchaPass logs the pass with its attempts, the correct answer
// counting as one, and posts the kinds and count of what the member sent
// while held, never the messages; the summary removes itself after 30s.
func reportCaptchaPass(bot *gotgbot.Bot, attempt *db.CaptchaAttempts, outcome captchaOutcome, stored []*models.StoredMessages) {
	actionlog.Join(bot, captchaLogChat(attempt.ChatID), "CAPTCHA_PASSED", attempt.UserID, outcome.name,
		actionlog.Field{Name: "Attempts", Value: fmt.Sprintf("%d/%d", attempt.Attempts+1, outcome.maxAttempts)},
	)
	if len(stored) == 0 {
		return
	}
	tr := i18n.MustNewTranslator(lang.GetGroupLanguage(context.Background(), attempt.ChatID))
	var kinds []string
	for _, msg := range stored {
		if kind := messageTypeToString(tr, msg.MessageType); !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	text := tr.String("captcha_stored_messages_summary",
		captchaStoredSummaryParams(formatting.MentionHtml(attempt.UserID, outcome.name), len(stored), strings.Join(kinds, ", ")))
	var sent *gotgbot.Message
	_ = ratelimit.GlobalSendLimiter().Do(context.Background(), func() error {
		var sendErr error
		sent, sendErr = helpers.SendMessageWithErrorHandling(bot, attempt.ChatID, text, &gotgbot.SendMessageOpts{ParseMode: formatting.HTML})
		return sendErr
	})
	if sent != nil {
		time.AfterFunc(30*time.Second, func() {
			defer error_handling.RecoverFromPanic("captchaSummaryMsgDelete", "captcha")
			_ = helpers.DeleteMessageWithErrorHandling(bot, attempt.ChatID, sent.MessageId)
		})
	}
}

// liftCaptchaMute lifts userID's captcha mute in chatID by the one failure
// rule, under the member lock and only while the captcha holds a mute to
// lift. A pending challenge or a 24-hour failure mute keeps the member muted,
// and its own ending lifts it. Without a scheduled unmute there is no captcha
// mute either: every captcha mute has a pending attempt or a scheduled unmute
// until it is lifted, so the restriction is someone else's or already lifted,
// and a stale lift (the worker's, a leave's) leaves it alone. Deciding and
// unmuting under the lock keeps a stale lift from landing after a newer mute.
// The lift restores the restriction the member had before the challenge
// (releaseCaptchaMute). Once lifted, or on a permanent Telegram error (member
// gone, chat gone, member now an admin) that leaves nothing to unmute, the
// hold ends and it is no failure. Any other error keeps a due scheduled
// unmute for the unmute worker and is returned.
func liftCaptchaMute(bot *gotgbot.Bot, chatID, userID int64) error {
	return captcha.WithMemberLock(userID, chatID, func(member captcha.MemberLock) error {
		if owed, err := member.HoldOwed(); err != nil || owed {
			return err
		}
		if scheduled, err := member.Scheduled(); err != nil || !scheduled {
			return err
		}
		kept, err := member.KeptRestriction()
		if err != nil {
			return err
		}
		if unmuteErr := releaseCaptchaMute(bot, chatID, userID, kept); unmuteErr != nil && !isPermanentUnmuteError(unmuteErr) {
			if err := member.ScheduleUnmute(time.Now()); err != nil {
				return errors.Join(unmuteErr, err)
			}
			return unmuteErr
		}
		return member.EndHold()
	})
}

// captchaKeptMinRemaining is the shortest remaining time a kept restriction
// is restored for: Telegram reads an until_date under 30 seconds away as
// "forever", so a restriction that close to its end is lifted instead.
const captchaKeptMinRemaining = 30 * time.Second

// releaseCaptchaMute replaces the captcha's mute of userID in chatID: with
// kept, the restriction they had before the challenge, while it still runs,
// and with the chat defaults otherwise.
func releaseCaptchaMute(bot *gotgbot.Bot, chatID, userID int64, kept *models.CaptchaKeptRestrictions) error {
	if kept == nil || (kept.UntilDate != 0 && time.Until(time.Unix(kept.UntilDate, 0)) < captchaKeptMinRemaining) {
		return unmuteCaptchaUser(bot, chatID, userID)
	}
	var permissions gotgbot.ChatPermissions
	if err := json.Unmarshal([]byte(kept.Permissions), &permissions); err != nil {
		log.Errorf("[Captcha] Kept restriction of user %d in chat %d is unreadable; restoring the chat defaults: %v", userID, chatID, err)
		return unmuteCaptchaUser(bot, chatID, userID)
	}
	_, err := bot.RestrictChatMember(chatID, userID, permissions, &gotgbot.RestrictChatMemberOpts{
		UseIndependentChatPermissions: true,
		UntilDate:                     kept.UntilDate,
	})
	return err
}

// keptRestrictionOf is member's restriction as a captcha hold keeps it, or
// nil when member is not restricted.
func keptRestrictionOf(member gotgbot.ChatMember) *models.CaptchaKeptRestrictions {
	m := member.MergeChatMember()
	if m.Status != "restricted" {
		return nil
	}
	permissions, err := json.Marshal(gotgbot.ChatPermissions{
		CanSendMessages:       m.CanSendMessages,
		CanSendAudios:         m.CanSendAudios,
		CanSendDocuments:      m.CanSendDocuments,
		CanSendPhotos:         m.CanSendPhotos,
		CanSendVideos:         m.CanSendVideos,
		CanSendVideoNotes:     m.CanSendVideoNotes,
		CanSendVoiceNotes:     m.CanSendVoiceNotes,
		CanSendPolls:          m.CanSendPolls,
		CanSendOtherMessages:  m.CanSendOtherMessages,
		CanAddWebPagePreviews: m.CanAddWebPagePreviews,
		CanReactToMessages:    helpers.Ptr(m.CanReactToMessages),
		CanEditTag:            helpers.Ptr(m.CanEditTag),
		CanChangeInfo:         m.CanChangeInfo,
		CanInviteUsers:        m.CanInviteUsers,
		CanPinMessages:        m.CanPinMessages,
		CanManageTopics:       helpers.Ptr(m.CanManageTopics),
	})
	if err != nil {
		return nil
	}
	return &models.CaptchaKeptRestrictions{Permissions: string(permissions), UntilDate: m.UntilDate}
}
