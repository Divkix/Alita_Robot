//go:build testtools

package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/approvals"
	"github.com/divkix/Alita_Robot/alita/db/captcha"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/i18n"
)

// pendingCaptchaAttempt stores an unexpired attempt for member 42 whose
// prompt is promptID (0: the prompt was never sent).
func pendingCaptchaAttempt(t *testing.T, chatID, promptID int64) *db.CaptchaAttempts {
	t.Helper()
	attempt, err := captcha.CreateCaptchaAttemptPreMessage(42, chatID, "7", 2)
	if err != nil {
		t.Fatalf("CreateCaptchaAttemptPreMessage() error = %v", err)
	}
	if promptID > 0 {
		if err := captcha.UpdateCaptchaAttemptMessageID(attempt.ID, promptID); err != nil {
			t.Fatalf("UpdateCaptchaAttemptMessageID() error = %v", err)
		}
		attempt.MessageID = promptID
	}
	t.Cleanup(func() {
		_ = captcha.DeleteCaptchaAttempt(42, chatID)
		_ = captcha.DeleteMutedUser(42, chatID)
	})
	return attempt
}

// finalRoundCaptchaAttempt stores an attempt already on its last round, so a
// correct answer settles it as the old single-round flow did.
func finalRoundCaptchaAttempt(t *testing.T, chatID, promptID int64) *db.CaptchaAttempts {
	t.Helper()
	attempt := pendingCaptchaAttempt(t, chatID, promptID)
	advanced, err := captcha.AdvanceCaptchaAttemptStage(
		attempt.ID,
		attempt.Answer,
		attempt.MessageID,
		attempt.RefreshCount,
		attempt.Stage,
		attempt.Answer,
		attempt.MessageID,
	)
	if err != nil || advanced == nil {
		t.Fatalf("AdvanceCaptchaAttemptStage() = (%+v, %v), want the final round", advanced, err)
	}
	return advanced
}

// assertCaptchaRows fails unless the attempt is gone and the chat has
// wantScheduled scheduled unmutes.
func assertCaptchaRows(t *testing.T, attempt *db.CaptchaAttempts, wantScheduled int) {
	t.Helper()
	if current, err := captcha.GetCaptchaAttemptByID(attempt.ID); err != nil || current != nil {
		t.Fatalf("attempt after settle = %#v, %v; want nil, nil", current, err)
	}
	users, err := captcha.GetMutedUsersForChat(attempt.ChatID)
	if err != nil || len(users) != wantScheduled {
		t.Fatalf("scheduled unmutes = (%+v, %v), want %d", users, err, wantScheduled)
	}
}

// tapCaptcha taps answer on attempt's prompt as member 42.
func tapCaptcha(bot *gotgbot.Bot, attempt *db.CaptchaAttempts, answer string) error {
	chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	member := gotgbot.User{Id: 42, FirstName: "Member"}
	data := encodeCallbackData("captcha_verify", map[string]string{"a": fmt.Sprint(attempt.ID), "s": answer})
	ctx := newModuleCallbackContext(bot, chat, member, data)
	ctx.CallbackQuery.Message = gotgbot.Message{MessageId: attempt.MessageID, Date: 1, Chat: chat, From: &member}
	return captchaModule.captchaVerifyCallback(bot, ctx)
}

// A pass lifts the mute by the same rule as a release; only an error retrying
// can fix tells the member the verification failed.
func TestCaptchaPassLiftsTheMuteByTheFailureRule(t *testing.T) {
	useRealLocales(t)
	for _, tt := range []struct {
		name          string
		unmuteErr     error
		wantErr       bool
		wantAnswer    string
		wantScheduled int
	}{
		{name: "unmute succeeds", wantAnswer: "✅ Verified successfully!"},
		{name: "member gone", unmuteErr: errors.New("Bad Request: USER_NOT_PARTICIPANT"), wantAnswer: "✅ Verified successfully!"},
		{name: "member is an admin", unmuteErr: errors.New("Bad Request: user is an administrator of the chat"), wantAnswer: "✅ Verified successfully!"},
		{name: "temporary failure", unmuteErr: errors.New("temporary Telegram failure"), wantErr: true, wantAnswer: "Failed to verify. Please contact an admin.", wantScheduled: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			if tt.unmuteErr != nil {
				client.errors["restrictChatMember"] = tt.unmuteErr
			}
			bot := newModuleTestBot(client)
			attempt := finalRoundCaptchaAttempt(t, uniqueModuleChatID(), 123)

			if err := tapCaptcha(bot, attempt, "7"); (err != nil) != tt.wantErr {
				t.Fatalf("captchaVerifyCallback() error = %v, want error %t", err, tt.wantErr)
			}
			assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(attempt.ChatID, 42))
			assertParams(t, client.onlyCall(t, "answerCallbackQuery"), map[string]any{"text": tt.wantAnswer})
			assertDeleted(t, client, attempt.ChatID, 123)
			assertCaptchaRows(t, attempt, tt.wantScheduled)
		})
	}
}

// After a pass the chat sees how many messages of which kinds the member sent
// while held, never the messages, and the confirmation.
func TestCaptchaPassSummarisesWhatTheMemberSentWhileHeld(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := finalRoundCaptchaAttempt(t, uniqueModuleChatID(), 123)
	for _, kind := range []int{db.TEXT, db.PHOTO, db.TEXT} {
		if err := captcha.StoreMessageForCaptcha(42, attempt.ChatID, attempt.ID, kind, "secret words", "", ""); err != nil {
			t.Fatalf("StoreMessageForCaptcha() error = %v", err)
		}
	}

	if err := tapCaptcha(bot, attempt, "7"); err != nil {
		t.Fatalf("captchaVerifyCallback() error = %v", err)
	}
	var texts []string
	for _, call := range client.callsFor("sendMessage") {
		texts = append(texts, fmt.Sprint(call.Params["text"]))
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"tried to send 3 message(s) (text, photo)", "has been verified and can now chat"} {
		if !strings.Contains(joined, want) {
			t.Errorf("sent messages %q, want one containing %q", texts, want)
		}
	}
	if strings.Contains(joined, "secret words") {
		t.Errorf("sent messages %q replay a stored message", texts)
	}
	assertDeleted(t, client, attempt.ChatID, 123)
	assertCaptchaRows(t, attempt, 0)
}

// A two-round challenge sends a fresh photo for the second round, rejects the
// old prompt, keeps the mute through the first pass, and unmutes exactly once
// after the second correct answer.
func TestCaptchaTwoRoundChallengeSendsTwoPhotosAndUnmutesOnce(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Captcha Chat"}
	if err := captcha.SetCaptchaEnabled(chat.Id, chat.Title, true); err != nil {
		t.Fatalf("SetCaptchaEnabled() error = %v", err)
	}
	t.Cleanup(func() {
		_ = captcha.DeleteCaptchaAttempt(42, chat.Id)
		_ = captcha.DeleteMutedUser(42, chat.Id)
	})

	if err := SendCaptcha(bot, newModuleMessageContext(bot, chat, gotgbot.User{Id: 777000, FirstName: "Telegram"}, "join"), 42, "Member"); err != nil {
		t.Fatalf("SendCaptcha() error = %v", err)
	}
	first, err := captcha.GetCaptchaAttempt(42, chat.Id)
	if err != nil || first == nil {
		t.Fatalf("GetCaptchaAttempt() = (%+v, %v), want the first challenge", first, err)
	}
	if first.Stage != 0 {
		t.Fatalf("first Stage = %d, want 0", first.Stage)
	}
	if calls := client.callsFor("sendPhoto"); len(calls) != 1 {
		t.Fatalf("sendPhoto calls = %d, want the first challenge", len(calls))
	}

	client.responses["sendPhoto"] = []byte(`{"message_id":9004,"date":1,"chat":{"id":-1001,"type":"supergroup","title":"Test Chat"},"photo":[{"file_id":"photo-2","file_unique_id":"photo-u2","width":160,"height":80}]}`)
	if err := tapCaptcha(bot, first, first.Answer); err != nil {
		t.Fatalf("captchaVerifyCallback(first round) error = %v", err)
	}
	if calls := client.callsFor("restrictChatMember"); len(calls) != 1 {
		t.Fatalf("restrictChatMember calls = %d, want only the hold after the first round", len(calls))
	}
	second, err := captcha.GetCaptchaAttempt(42, chat.Id)
	if err != nil || second == nil {
		t.Fatalf("GetCaptchaAttempt() after round one = (%+v, %v), want the next challenge", second, err)
	}
	if second.Stage != 1 || second.MessageID != 9004 {
		t.Fatalf("second challenge = %+v, want stage 1 and message 9004", second)
	}
	if calls := client.callsFor("sendPhoto"); len(calls) != 2 {
		t.Fatalf("sendPhoto calls = %d, want a fresh photo for round two", len(calls))
	}
	assertDeleted(t, client, chat.Id, first.MessageID)
	roundText, _ := i18n.MustNewTranslator("en").GetString("captcha_round_correct")
	assertParams(t, client.onlyCall(t, "answerCallbackQuery"), map[string]any{"text": roundText})

	if err := tapCaptcha(bot, second, second.Answer); err != nil {
		t.Fatalf("captchaVerifyCallback(second round) error = %v", err)
	}
	if calls := client.callsFor("restrictChatMember"); len(calls) != 2 {
		t.Fatalf("restrictChatMember calls = %d, want the hold and one unmute", len(calls))
	}
	if current, err := captcha.GetCaptchaAttempt(42, chat.Id); err != nil || current != nil {
		t.Fatalf("GetCaptchaAttempt() after the final round = (%+v, %v), want settled", current, err)
	}
}

// A button from a passed round is dead: the attempt now points at the new
// prompt, so an old answer neither advances it nor lifts the mute.
func TestCaptchaStaleFirstRoundButtonIsRejected(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 102)
	advanced, err := captcha.AdvanceCaptchaAttemptStage(
		attempt.ID,
		attempt.Answer,
		attempt.MessageID,
		attempt.RefreshCount,
		attempt.Stage,
		"9",
		103,
	)
	if err != nil || advanced == nil {
		t.Fatalf("AdvanceCaptchaAttemptStage() = (%+v, %v), want the next round", advanced, err)
	}

	if err := tapCaptcha(bot, attempt, attempt.Answer); err != nil {
		t.Fatalf("captchaVerifyCallback(stale) error = %v", err)
	}
	if calls := client.callsFor("sendPhoto"); len(calls) != 0 {
		t.Fatalf("sendPhoto calls = %d, want no challenge for a stale button", len(calls))
	}
	if calls := client.callsFor("restrictChatMember"); len(calls) != 0 {
		t.Fatalf("restrictChatMember calls = %d, want no unmute for a stale button", len(calls))
	}
	current, err := captcha.GetCaptchaAttemptByID(attempt.ID)
	if err != nil || current == nil {
		t.Fatalf("GetCaptchaAttemptByID() = (%+v, %v), want the attempt unchanged", current, err)
	}
	if current.Stage != advanced.Stage || current.Answer != "9" || current.MessageID != 103 || current.Attempts != 0 {
		t.Fatalf("attempt after stale button = %+v, want stage/answer/prompt unchanged", current)
	}
}

// captchaRaceClient runs onSend after a successful sendPhoto, so a test can
// move the attempt between the handler's read and its stage CAS.
type captchaRaceClient struct {
	*moduleBotClient
	onSend func()
}

func (c *captchaRaceClient) RequestWithContext(ctx context.Context, token, method string, params map[string]any, opts *gotgbot.RequestOpts) (json.RawMessage, error) {
	resp, err := c.moduleBotClient.RequestWithContext(ctx, token, method, params, opts)
	if method == "sendPhoto" && err == nil && c.onSend != nil {
		c.onSend()
	}
	return resp, err
}

// When the stage CAS loses after the next challenge was sent, the handler
// removes that message and leaves the member muted; it never unmutes on a
// failed advance.
func TestCaptchaFailedAdvanceDoesNotUnmute(t *testing.T) {
	base := newModuleBotClient()
	client := &captchaRaceClient{moduleBotClient: base}
	bot := newModuleTestBot(base)
	bot.BotClient = client
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 102)
	client.onSend = func() {
		if err := db.DB.Model(&db.CaptchaAttempts{}).Where("id = ?", attempt.ID).
			Update("answer", "moved-on").Error; err != nil {
			t.Errorf("move attempt answer: %v", err)
		}
	}

	if err := tapCaptcha(bot, attempt, attempt.Answer); err != nil {
		t.Fatalf("captchaVerifyCallback(failed advance) error = %v", err)
	}
	if calls := client.callsFor("restrictChatMember"); len(calls) != 0 {
		t.Fatalf("restrictChatMember calls = %d, want no unmute after a failed advance", len(calls))
	}
	assertDeleted(t, base, attempt.ChatID, 9003)
	current, err := captcha.GetCaptchaAttemptByID(attempt.ID)
	if err != nil || current == nil {
		t.Fatalf("GetCaptchaAttemptByID() = (%+v, %v), want the attempt", current, err)
	}
	if current.Stage != 0 || current.MessageID != 102 || current.Answer != "moved-on" {
		t.Fatalf("attempt after failed advance = %+v, want it still on the first prompt", current)
	}
}

func TestSettleCaptchaReleaseLiftsTheMuteByTheFailureRule(t *testing.T) {
	temporary := errors.New("temporary Telegram failure")
	for _, tt := range []struct {
		name          string
		unmuteErr     error
		wantErr       error
		wantScheduled int
	}{
		{name: "unmute succeeds"},
		{name: "member gone", unmuteErr: errors.New("Bad Request: USER_NOT_PARTICIPANT")},
		{name: "chat gone", unmuteErr: errors.New("Forbidden: the group chat was deactivated")},
		{name: "member is an admin", unmuteErr: errors.New("Bad Request: user is an administrator of the chat")},
		{name: "temporary failure", unmuteErr: temporary, wantErr: temporary, wantScheduled: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			if tt.unmuteErr != nil {
				client.errors["restrictChatMember"] = tt.unmuteErr
			}
			bot := newModuleTestBot(client)
			attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)

			settled, _, err := settleCaptchaAttempt(bot, attempt, captchaReleased)
			if !settled || !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, %v)", settled, err, tt.wantErr)
			}
			assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(attempt.ChatID, 42))
			assertDeleted(t, client, attempt.ChatID, 123)
			assertCaptchaRows(t, attempt, tt.wantScheduled)
		})
	}
}

func TestSettleCaptchaReleaseWithPromptAlreadyRemoved(t *testing.T) {
	client := newModuleBotClient()
	client.errors["deleteMessage"] = errors.New("Bad Request: message to delete not found")
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)

	if settled, _, err := settleCaptchaAttempt(bot, attempt, captchaReleased); !settled || err != nil {
		t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, nil)", settled, err)
	}
	client.onlyCall(t, "restrictChatMember")
	assertCaptchaRows(t, attempt, 0)
}

func TestSettleCaptchaReleaseOfAnAttemptWhosePromptWasNeverSent(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 0)

	if settled, _, err := settleCaptchaAttempt(bot, attempt, captchaReleased); !settled || err != nil {
		t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, nil)", settled, err)
	}
	client.onlyCall(t, "restrictChatMember")
	if calls := client.callsFor("deleteMessage"); len(calls) != 0 {
		t.Fatalf("deleteMessage calls = %d, want none for a prompt never sent", len(calls))
	}
	assertCaptchaRows(t, attempt, 0)
}

func TestSettleCaptchaSecondEndingDoesNothing(t *testing.T) {
	release := func(t *testing.T, bot *gotgbot.Bot, attempt *db.CaptchaAttempts) bool {
		t.Helper()
		settled, _, err := settleCaptchaAttempt(bot, attempt, captchaReleased)
		if err != nil {
			t.Fatalf("settleCaptchaAttempt() error = %v", err)
		}
		return settled
	}
	pass := func(t *testing.T, bot *gotgbot.Bot, attempt *db.CaptchaAttempts) bool {
		t.Helper()
		before := len(bot.BotClient.(*moduleBotClient).callsFor("restrictChatMember"))
		if err := tapCaptcha(bot, attempt, "7"); err != nil {
			t.Fatalf("captchaVerifyCallback() error = %v", err)
		}
		return len(bot.BotClient.(*moduleBotClient).callsFor("restrictChatMember")) > before
	}
	// timeout is the timer firing on a chat that kicks on failure.
	timeout := func(t *testing.T, bot *gotgbot.Bot, attempt *db.CaptchaAttempts) bool {
		t.Helper()
		settled, _, err := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedTimeout, "kick"))
		if err != nil {
			t.Fatalf("settleCaptchaAttempt() error = %v", err)
		}
		return settled
	}
	left := func(t *testing.T, bot *gotgbot.Bot, attempt *db.CaptchaAttempts) bool {
		t.Helper()
		settled, _, err := settleCaptchaAttempt(bot, attempt, captchaLeft)
		if err != nil {
			t.Fatalf("settleCaptchaAttempt() error = %v", err)
		}
		return settled
	}
	type ending func(*testing.T, *gotgbot.Bot, *db.CaptchaAttempts) bool
	for _, tt := range []struct {
		name          string
		first, second ending
	}{
		{"release then release", release, release},
		{"pass then release", pass, release},
		{"release then pass", release, pass},
		{"pass then timeout", pass, timeout},
		{"timeout then pass", timeout, pass},
		{"timeout then timeout", timeout, timeout},
		{"release then timeout", release, timeout},
		{"timeout then release", timeout, release},
		{"left then pass", left, pass},
		{"left then timeout", left, timeout},
		{"release then left", release, left},
		{"timeout then left", timeout, left},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			attempt := finalRoundCaptchaAttempt(t, uniqueModuleChatID(), 123)

			if !tt.first(t, bot, attempt) {
				t.Fatal("first ending did not settle the attempt")
			}
			counts := func() map[string]int {
				got := map[string]int{}
				for _, method := range []string{"restrictChatMember", "banChatMember", "unbanChatMember", "deleteMessage"} {
					got[method] = len(client.callsFor(method))
				}
				return got
			}
			before := counts()
			if tt.second(t, bot, attempt) {
				t.Fatal("second ending settled the attempt again")
			}
			if after := counts(); !reflect.DeepEqual(after, before) {
				t.Fatalf("member and prompt calls after second ending = %v, want %v", after, before)
			}
			assertCaptchaRows(t, attempt, 0)
		})
	}
}

// A pass claims only with the right answer on the prompt the member is
// looking at: a wrong answer, an older image or another prompt settles nothing.
func TestSettleCaptchaPassClaimsOnlyTheRightAnswerOnTheCurrentPrompt(t *testing.T) {
	for _, tt := range []struct {
		name         string
		answer       string
		refreshCount int
		promptID     int64
		wantSettled  bool
	}{
		{name: "wrong answer", answer: "8", promptID: 123},
		{name: "older image", answer: "7", refreshCount: 1, promptID: 123},
		{name: "another prompt", answer: "7", promptID: 456},
		{name: "right answer on the current prompt", answer: "7", promptID: 123, wantSettled: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
			seen := *attempt
			seen.MessageID = tt.promptID

			settled, _, err := settleCaptchaAttempt(bot, &seen, captchaPassed(tt.answer, tt.refreshCount, "Member", 3))
			if settled != tt.wantSettled || err != nil {
				t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (%v, nil)", settled, err, tt.wantSettled)
			}
			if tt.wantSettled {
				client.onlyCall(t, "restrictChatMember")
				assertDeleted(t, client, attempt.ChatID, 123)
				assertCaptchaRows(t, attempt, 0)
				return
			}
			for _, method := range []string{"restrictChatMember", "deleteMessage"} {
				if calls := client.callsFor(method); len(calls) != 0 {
					t.Fatalf("%s calls = %d, want none when the claim fails", method, len(calls))
				}
			}
			if current, err := captcha.GetCaptchaAttemptByID(attempt.ID); err != nil || current == nil {
				t.Fatalf("attempt after a failed claim = (%v, %v), want it kept", current, err)
			}
		})
	}
}

func TestExpiredCaptchaEndsAsReleaseAfterApproveOrCaptchaOff(t *testing.T) {
	for _, approved := range []bool{true, false} {
		t.Run(fmt.Sprintf("approved=%t", approved), func(t *testing.T) {
			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			chatID := uniqueModuleChatID()
			if approved {
				if err := captcha.SetCaptchaEnabled(chatID, "Captcha Chat", true); err != nil {
					t.Fatalf("SetCaptchaEnabled() error = %v", err)
				}
				if err := approvals.AddApprovedUser(chatID, 42, 777000, "trusted"); err != nil {
					t.Fatalf("AddApprovedUser() error = %v", err)
				}
				t.Cleanup(func() { _ = approvals.RemoveApprovedUser(chatID, 42) })
			}
			attempt := pendingCaptchaAttempt(t, chatID, 123)
			past := time.Now().Add(-time.Minute)
			if err := db.DB.Model(&db.CaptchaAttempts{}).Where("id = ?", attempt.ID).Updates(map[string]any{"created_at": past.Add(-time.Minute), "expires_at": past}).Error; err != nil {
				t.Fatalf("expire attempt error = %v", err)
			}

			if err := startCaptchaAfterRestart(t, bot); err != nil {
				t.Fatalf("StartCaptchaLifecycle() error = %v", err)
			}
			// The restart settles every stored attempt; count this chat's.
			for _, method := range []string{"banChatMember", "unbanChatMember", "sendMessage"} {
				if calls := callsToChat(client, method, chatID); len(calls) != 0 {
					t.Fatalf("%s calls = %d, want none for a release", method, len(calls))
				}
			}
			if calls := callsToChat(client, "restrictChatMember", chatID); len(calls) != 1 {
				t.Fatalf("restrictChatMember calls = %d, want the unmute", len(calls))
			}
			assertDeleted(t, client, chatID, 123)
			assertCaptchaRows(t, attempt, 0)
		})
	}
}

// A newcomer who is gone by the time the undelivered challenge is rolled back
// leaves nothing to unmute: they are welcomed and no unmute is scheduled.
func TestUndeliveredCaptchaForAGoneMemberSchedulesNoUnmute(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	client.errors["sendPhoto"] = errors.New("http2: timeout awaiting response headers")
	client.errors["getChat"] = errors.New("Forbidden: the group chat was deactivated")
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Captcha Chat"}
	if err := captcha.SetCaptchaEnabled(chat.Id, chat.Title, true); err != nil {
		t.Fatalf("SetCaptchaEnabled() error = %v", err)
	}
	t.Cleanup(func() { _ = captcha.DeleteMutedUser(42, chat.Id) })

	err := SendCaptcha(bot, newModuleMessageContext(bot, chat, gotgbot.User{Id: 777000}, "join"), 42, "Member")
	if !errors.Is(err, errCaptchaDeliverySkipped) {
		t.Fatalf("SendCaptcha() error = %v, want the challenge skipped so the member is welcomed", err)
	}
	if attempt, getErr := captcha.GetCaptchaAttempt(42, chat.Id); getErr != nil || attempt != nil {
		t.Fatalf("GetCaptchaAttempt() = (%+v, %v), want no attempt", attempt, getErr)
	}
	if users, getErr := captcha.GetMutedUsersForChat(chat.Id); getErr != nil || len(users) != 0 {
		t.Fatalf("scheduled unmutes = (%+v, %v), want none for a member who is gone", users, getErr)
	}
}

// memberCalls counts the calls that act on a member.
func memberCalls(client *moduleBotClient) map[string]int {
	got := map[string]int{}
	for _, method := range []string{"unbanChatMember", "banChatMember", "restrictChatMember"} {
		got[method] = len(client.callsFor(method))
	}
	return got
}

// A newcomer who does not answer in time gets the chat's failure action
// once, the group a notice and a ban its record; a 24-hour mute keeps its
// scheduled unmute, which is its timer.
func TestCaptchaTimeoutAppliesTheChatsFailureActionOnce(t *testing.T) {
	for _, tt := range []struct{ action, method string }{
		{"kick", "unbanChatMember"},
		{"ban", "banChatMember"},
		{"mute", "restrictChatMember"},
	} {
		t.Run(tt.action, func(t *testing.T) {
			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)

			settled, _, err := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedTimeout, tt.action))
			if !settled || err != nil {
				t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, nil)", settled, err)
			}
			want := map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 0, tt.method: 1}
			if got := memberCalls(client); !reflect.DeepEqual(got, want) {
				t.Fatalf("member calls = %v, want %v", got, want)
			}
			assertParams(t, client.onlyCall(t, tt.method), targetParams(attempt.ChatID, 42))
			assertParams(t, client.onlyCall(t, "sendMessage"), map[string]any{"chat_id": attempt.ChatID})
			assertDeleted(t, client, attempt.ChatID, 123)

			records := banRecordsOf(t, attempt.ChatID)
			if tt.action == "ban" {
				if len(records) != 1 || records[0].UserId != 42 || records[0].Source != models.BanSourceCaptcha ||
					records[0].SourceDetail != captchaFailedTimeout || records[0].BannedBy != 0 || records[0].Until != nil {
					t.Fatalf("ban records = %+v, want one permanent captcha ban by the bot", records)
				}
			} else if len(records) != 0 {
				t.Fatalf("ban records = %+v, want none for %s", records, tt.action)
			}
			if tt.action != "mute" {
				assertCaptchaRows(t, attempt, 0)
				return
			}
			// The 24h end is captcha's own schedule; Telegram gets no until_date.
			if until := client.onlyCall(t, "restrictChatMember").Params["until_date"]; until != nil {
				t.Fatalf("failure mute until_date = %v, want none", until)
			}
			assertCaptchaRows(t, attempt, 1)
			users, _ := captcha.GetMutedUsersForChat(attempt.ChatID)
			if left := time.Until(users[0].UnmuteAt); left < 23*time.Hour || left > 24*time.Hour {
				t.Fatalf("scheduled unmute in %v, want 24h", left)
			}
		})
	}
}

// When the failure action fails the mute is lifted as for a release, and
// nothing claims the action happened. The refused action is no error: only an
// unmute kept for the unmute worker is left to retry.
func TestCaptchaFailureActionThatFailsLiftsTheMuteAsForARelease(t *testing.T) {
	temporary := errors.New("temporary Telegram failure")
	for _, tt := range []struct {
		name, action, method string
		actionErr            error
		// The mute and the unmute are both restrictChatMember calls.
		wantMember    map[string]int
		wantScheduled int
		wantErr       error
	}{
		{name: "kick", action: "kick", method: "unbanChatMember", actionErr: temporary,
			wantMember: map[string]int{"unbanChatMember": 2, "banChatMember": 0, "restrictChatMember": 1}},
		{name: "ban", action: "ban", method: "banChatMember", actionErr: temporary,
			wantMember: map[string]int{"unbanChatMember": 0, "banChatMember": 1, "restrictChatMember": 1}},
		{name: "mute, unmute fails too", action: "mute", method: "restrictChatMember", actionErr: temporary,
			wantMember: map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 2}, wantScheduled: 1, wantErr: temporary},
		{name: "mute, member gone meanwhile", action: "mute", method: "restrictChatMember", actionErr: errors.New("Bad Request: USER_NOT_PARTICIPANT"),
			wantMember: map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			client.errors[tt.method] = tt.actionErr
			bot := newModuleTestBot(client)
			attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)

			settled, _, err := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedTimeout, tt.action))
			var joined interface{ Unwrap() []error }
			if !settled || (tt.wantErr == nil && err != nil) || !errors.Is(err, tt.wantErr) || errors.As(err, &joined) {
				t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, %v): only the unmute left to retry", settled, err, tt.wantErr)
			}
			if got := memberCalls(client); !reflect.DeepEqual(got, tt.wantMember) {
				t.Fatalf("member calls = %v, want %v", got, tt.wantMember)
			}
			if calls := client.callsFor("sendMessage"); len(calls) != 0 {
				t.Fatalf("sendMessage calls = %d, want no notice of an action that failed", len(calls))
			}
			if records := banRecordsOf(t, attempt.ChatID); len(records) != 0 {
				t.Fatalf("ban records = %+v, want none", records)
			}
			assertDeleted(t, client, attempt.ChatID, 123)
			assertCaptchaRows(t, attempt, tt.wantScheduled)
			if tt.wantScheduled == 1 {
				users, _ := captcha.GetMutedUsersForChat(attempt.ChatID)
				if time.Until(users[0].UnmuteAt) > time.Minute {
					t.Fatalf("scheduled unmute at %v, want the release's, not the 24h mute's", users[0].UnmuteAt)
				}
			}
		})
	}
}

// A newcomer who left before the timer fired, or whom someone else banned,
// gets no action, and that ban is not lifted.
func TestCaptchaFailureLeavesAGoneOrBannedMemberAlone(t *testing.T) {
	for _, state := range []string{"left", "kicked", "missing"} {
		for _, action := range []string{"kick", "ban", "mute"} {
			t.Run(state+"/"+action, func(t *testing.T) {
				client := newModuleBotClient()
				if state == "missing" {
					client.errors["getChatMember"] = &gotgbot.TelegramError{Method: "getChatMember", Code: 400, Description: "Bad Request: member not found"}
				} else {
					client.membersByUser = map[string]json.RawMessage{
						"42": json.RawMessage(fmt.Sprintf(`{"status":%q,"until_date":0,"user":{"id":42,"is_bot":false,"first_name":"Member"}}`, state)),
					}
				}
				bot := newModuleTestBot(client)
				attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)

				settled, _, err := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedTimeout, action))
				if !settled || err != nil {
					t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, nil)", settled, err)
				}
				if got, want := memberCalls(client), (map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 0}); !reflect.DeepEqual(got, want) {
					t.Fatalf("member calls = %v, want none", got)
				}
				if calls := client.callsFor("sendMessage"); len(calls) != 0 {
					t.Fatalf("sendMessage calls = %d, want no notice", len(calls))
				}
				assertDeleted(t, client, attempt.ChatID, 123)
				assertCaptchaRows(t, attempt, 0)
			})
		}
	}
}

// A newcomer muted as the failure action is unmuted by the unmute worker
// once the 24 hours are up.
func TestCaptchaFailureMuteIsLiftedAfter24Hours(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
	if settled, _, err := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedTimeout, "mute")); !settled || err != nil {
		t.Fatalf("settleCaptchaAttempt() = (%v, %v), want (true, nil)", settled, err)
	}
	unmuteExpiredCaptchaUsers(context.Background(), bot)
	// The worker also lifts other chats' due unmutes; count this chat's.
	if calls := callsToChat(client, "restrictChatMember", attempt.ChatID); len(calls) != 1 {
		t.Fatalf("restrictChatMember calls = %d, want the mute only before 24h", len(calls))
	}

	// 24 hours pass.
	if err := db.DB.Model(&models.CaptchaMutedUsers{}).Where("chat_id = ?", attempt.ChatID).
		Update("unmute_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("move unmute_at error = %v", err)
	}
	unmuteExpiredCaptchaUsers(context.Background(), bot)
	calls := callsToChat(client, "restrictChatMember", attempt.ChatID)
	if len(calls) != 2 {
		t.Fatalf("restrictChatMember calls = %d, want the mute and its lift", len(calls))
	}
	assertParams(t, calls[1], targetParams(attempt.ChatID, 42))
	assertCaptchaRows(t, attempt, 0)
}

// Wrong answers up to the limit fail the attempt: the chat's action is
// applied once and the alert names it.
func TestCaptchaWrongAnswersUpToTheLimitFailTheAttempt(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
	if err := captcha.SetCaptchaFailureAction(attempt.ChatID, "Captcha Chat", "ban"); err != nil {
		t.Fatalf("SetCaptchaFailureAction() error = %v", err)
	}
	if err := captcha.SetCaptchaMaxAttempts(attempt.ChatID, "Captcha Chat", 2); err != nil {
		t.Fatalf("SetCaptchaMaxAttempts() error = %v", err)
	}
	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadCaptcha(dispatcher)
	chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	data := encodeCallbackData("captcha_verify", map[string]string{"a": fmt.Sprint(attempt.ID), "s": "8"})
	tap := func() {
		t.Helper()
		ctx := newModuleCallbackContext(bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, data)
		ctx.CallbackQuery.Message = gotgbot.Message{MessageId: attempt.MessageID, Date: 1, Chat: chat}
		if err := dispatcher.ProcessUpdate(bot, ctx.Update, nil); err != nil {
			t.Fatalf("ProcessUpdate() error = %v", err)
		}
	}
	tr := i18n.MustNewTranslator("en")

	tap()
	remaining, _ := tr.GetString("captcha_wrong_answer_remaining", i18n.TranslationParams{"d": 1})
	assertParams(t, client.onlyCall(t, "answerCallbackQuery"), map[string]any{"text": remaining})
	if calls := client.callsFor("banChatMember"); len(calls) != 0 {
		t.Fatalf("banChatMember calls = %d, want none before the limit", len(calls))
	}

	tap()
	assertParams(t, client.onlyCall(t, "banChatMember"), targetParams(attempt.ChatID, 42))
	banned, _ := tr.GetString("captcha_action_banned")
	final, _ := tr.GetString("captcha_wrong_answer_final", i18n.TranslationParams{"s": banned})
	answers := client.callsFor("answerCallbackQuery")
	if len(answers) != 2 {
		t.Fatalf("answerCallbackQuery calls = %d, want 2", len(answers))
	}
	assertParams(t, answers[1], map[string]any{"text": final, "show_alert": true})
	assertDeleted(t, client, attempt.ChatID, 123)
	if records := banRecordsOf(t, attempt.ChatID); len(records) != 1 || records[0].SourceDetail != captchaFailedWrongAnswers {
		t.Fatalf("ban records = %+v, want one for wrong answers", records)
	}
	assertCaptchaRows(t, attempt, 0)
}

// The last wrong answer of a member the action cannot reach, gone or banned by
// someone else, or one Telegram refuses, names no action in the alert.
func TestCaptchaFinalWrongAnswerWithNoActionNamesNone(t *testing.T) {
	useRealLocales(t)
	for _, tt := range []struct {
		name   string
		member string
		errs   map[string]error
	}{
		{name: "left", member: "left"},
		{name: "banned by someone else", member: "kicked"},
		{name: "refused", errs: map[string]error{"banChatMember": errors.New("temporary Telegram failure")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			for method, err := range tt.errs {
				client.errors[method] = err
			}
			if tt.member != "" {
				client.membersByUser = map[string]json.RawMessage{
					"42": json.RawMessage(fmt.Sprintf(`{"status":%q,"until_date":0,"user":{"id":42,"is_bot":false,"first_name":"Member"}}`, tt.member)),
				}
			}
			bot := newModuleTestBot(client)
			attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
			if err := captcha.SetCaptchaFailureAction(attempt.ChatID, "Captcha Chat", "ban"); err != nil {
				t.Fatalf("SetCaptchaFailureAction() error = %v", err)
			}
			if err := captcha.SetCaptchaMaxAttempts(attempt.ChatID, "Captcha Chat", 1); err != nil {
				t.Fatalf("SetCaptchaMaxAttempts() error = %v", err)
			}
			dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
			LoadCaptcha(dispatcher)
			chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
			data := encodeCallbackData("captcha_verify", map[string]string{"a": fmt.Sprint(attempt.ID), "s": "8"})
			ctx := newModuleCallbackContext(bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, data)
			ctx.CallbackQuery.Message = gotgbot.Message{MessageId: attempt.MessageID, Date: 1, Chat: chat}
			if err := dispatcher.ProcessUpdate(bot, ctx.Update, nil); err != nil {
				t.Fatalf("ProcessUpdate() error = %v", err)
			}

			text, _ := i18n.MustNewTranslator("en").GetString("captcha_error_processing")
			assertParams(t, client.onlyCall(t, "answerCallbackQuery"), map[string]any{"text": text})
			assertCaptchaRows(t, attempt, 0)
		})
	}
}

// startCaptchaAfterRestart starts the captcha lifecycle as the bot does when
// it starts, over the attempts stored now, and stops it when the test ends.
func startCaptchaAfterRestart(t *testing.T, bot *gotgbot.Bot) error {
	t.Helper()
	captchaLifecycleMu.Lock()
	oldCtx, oldStop, oldDone := captchaLifecycleCtx, captchaLifecycleStop, captchaLifecycleDone
	captchaLifecycleOnce, captchaLifecycleErr = sync.Once{}, nil
	captchaLifecycleCtx, captchaLifecycleStop, captchaLifecycleDone = nil, nil, false
	captchaLifecycleMu.Unlock()
	t.Cleanup(func() {
		StopCaptchaLifecycle()
		captchaLifecycleMu.Lock()
		captchaLifecycleOnce, captchaLifecycleErr = sync.Once{}, nil
		captchaLifecycleCtx, captchaLifecycleStop, captchaLifecycleDone = oldCtx, oldStop, oldDone
		captchaLifecycleMu.Unlock()
	})
	return StartCaptchaLifecycle(bot)
}

// After a restart an expired attempt is settled at once, one whose prompt was
// never sent is released, and a running one keeps its timeout and what the
// member sent so far: it fails when the timeout runs out, not before. An
// unmute Telegram refuses does not stop the start; the unmute worker retries.
func TestCaptchaRestartSettlesStoredAttempts(t *testing.T) {
	client := newModuleBotClient()
	client.errorsByUser = map[string]error{"restrictChatMember|43": errors.New("temporary Telegram failure")}
	bot := newModuleTestBot(client)
	now := time.Now()
	stored := map[string]*db.CaptchaAttempts{}
	for name, a := range map[string]struct {
		user, prompt int64
		expiresAt    time.Time
	}{
		"expired":        {42, 123, now.Add(-time.Minute)},
		"running":        {42, 123, now.Add(time.Second)},
		"unsent":         {42, 0, now.Add(time.Minute)},
		"unsent refused": {43, 0, now.Add(time.Minute)},
	} {
		attempt := &db.CaptchaAttempts{UserID: a.user, ChatID: uniqueModuleChatID(), Answer: "7", MessageID: a.prompt, CreatedAt: now.Add(-2 * time.Minute), ExpiresAt: a.expiresAt}
		if err := captcha.SetCaptchaEnabled(attempt.ChatID, "Captcha Chat", true); err != nil {
			t.Fatalf("SetCaptchaEnabled() error = %v", err)
		}
		if err := db.DB.Create(attempt).Error; err != nil {
			t.Fatalf("create %s attempt error = %v", name, err)
		}
		if err := captcha.StoreMessageForCaptcha(a.user, attempt.ChatID, attempt.ID, db.TEXT, "held", "", ""); err != nil {
			t.Fatalf("StoreMessageForCaptcha() error = %v", err)
		}
		t.Cleanup(func() {
			_ = captcha.DeleteCaptchaAttempt(a.user, attempt.ChatID)
			_ = captcha.DeleteMutedUser(a.user, attempt.ChatID)
		})
		stored[name] = attempt
	}
	expired, running, unsent, refused := stored["expired"], stored["running"], stored["unsent"], stored["unsent refused"]

	if err := startCaptchaAfterRestart(t, bot); err != nil {
		t.Fatalf("StartCaptchaLifecycle() error = %v", err)
	}
	if calls := callsToChat(client, "unbanChatMember", expired.ChatID); len(calls) != 1 {
		t.Fatalf("expired attempt kicks = %d, want 1 at once", len(calls))
	}
	assertDeleted(t, client, expired.ChatID, 123)
	assertCaptchaRows(t, expired, 0)
	if n, err := captcha.CountStoredMessagesForAttempt(expired.ID); err != nil || n != 0 {
		t.Fatalf("expired attempt's held messages = (%d, %v), want 0", n, err)
	}
	for _, attempt := range []*db.CaptchaAttempts{unsent, refused} {
		if calls := callsToChat(client, "restrictChatMember", attempt.ChatID); len(calls) != 1 {
			t.Fatalf("unsent attempt unmutes = %d, want 1", len(calls))
		}
		if calls := callsToChat(client, "deleteMessage", attempt.ChatID); len(calls) != 0 {
			t.Fatalf("unsent attempt prompt deletes = %d, want none", len(calls))
		}
	}
	assertCaptchaRows(t, unsent, 0)
	assertCaptchaRows(t, refused, 1)
	if calls := callsToChat(client, "unbanChatMember", running.ChatID); len(calls) != 0 {
		t.Fatalf("running attempt kicks = %d, want none before its timeout", len(calls))
	}
	if current, err := captcha.GetCaptchaAttemptByID(running.ID); err != nil || current == nil {
		t.Fatalf("running attempt after restart = (%v, %v), want it kept", current, err)
	}
	if n, err := captcha.CountStoredMessagesForAttempt(running.ID); err != nil || n != 1 {
		t.Fatalf("running attempt's held messages = (%d, %v), want 1", n, err)
	}

	waitForModuleCondition(t, func() bool { return len(callsToChat(client, "unbanChatMember", running.ChatID)) == 1 })
	StopCaptchaLifecycle()
	if time.Now().Before(running.ExpiresAt) {
		t.Fatalf("running attempt failed before its timeout %v", running.ExpiresAt)
	}
	assertDeleted(t, client, running.ChatID, 123)
	assertCaptchaRows(t, running, 0)
}

// /approve on a member held by a challenge releases them: the mute is lifted,
// the prompt removed, and no ending is left to punish them later.
func TestApproveReleasesAPendingCaptcha(t *testing.T) {
	useRealLocales(t)
	f := newAdminChatFixture(t)
	attempt := pendingCaptchaAttempt(t, f.chat.Id, 123)
	d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadApprovals(d)

	if err := d.ProcessUpdate(f.bot, newModuleMessageContext(f.bot, f.chat, f.admin, "/approve 42").Update, nil); err != nil {
		t.Fatal(err)
	}
	if !approvals.IsUserApproved(f.chat.Id, 42) {
		t.Fatal("member 42 not approved")
	}
	assertParams(t, f.client.onlyCall(t, "restrictChatMember"), targetParams(f.chat.Id, 42))
	assertDeleted(t, f.client, f.chat.Id, 123)
	assertCaptchaRows(t, attempt, 0)
	if settled, _, err := settleCaptchaAttempt(f.bot, attempt, captchaFailed(captchaFailedTimeout, "ban")); settled || err != nil {
		t.Fatalf("timeout after /approve = (%v, %v), want (false, nil)", settled, err)
	}
	if got, want := memberCalls(f.client), (map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 1}); !reflect.DeepEqual(got, want) {
		t.Fatalf("member calls = %v, want only the unmute", got)
	}
}

// A member who leaves while held loses the challenge: the prompt goes, nothing
// is done to the member, and joining again starts a fresh challenge with
// nothing of the old one left over.
func TestLeaveEndsAPendingCaptchaAndRejoinStartsAFreshOne(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Captcha Chat"}
	member := gotgbot.User{Id: 42, FirstName: "Member"}
	actor := gotgbot.User{Id: 777000, FirstName: "Telegram"}
	if err := captcha.SetCaptchaEnabled(chat.Id, chat.Title, true); err != nil {
		t.Fatalf("SetCaptchaEnabled() error = %v", err)
	}
	old := pendingCaptchaAttempt(t, chat.Id, 123)
	if err := captcha.StoreMessageForCaptcha(42, chat.Id, old.ID, db.TEXT, "held", "", ""); err != nil {
		t.Fatalf("StoreMessageForCaptcha() error = %v", err)
	}
	d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadGreetings(d)
	dispatch := func(from, to gotgbot.ChatMember) {
		t.Helper()
		if err := d.ProcessUpdate(bot, newChatMemberContext(bot, chat, actor, from, to).Update, nil); err != nil {
			t.Fatalf("ProcessUpdate() error = %v", err)
		}
	}

	dispatch(gotgbot.ChatMemberRestricted{User: member, IsMember: true}, gotgbot.ChatMemberLeft{User: member})
	assertDeleted(t, client, chat.Id, 123)
	assertCaptchaRows(t, old, 0)
	if settled, _, err := settleCaptchaAttempt(bot, old, captchaFailed(captchaFailedTimeout, "ban")); settled || err != nil {
		t.Fatalf("timeout after the leave = (%v, %v), want (false, nil)", settled, err)
	}
	// The leave lifts the hold, since Telegram keeps a restriction across a
	// leave, and nothing else acts on the member.
	if got, want := memberCalls(client), (map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 1}); !reflect.DeepEqual(got, want) {
		t.Fatalf("member calls after the leave = %v, want only the lift", got)
	}
	assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(chat.Id, 42))

	dispatch(gotgbot.ChatMemberLeft{User: member}, gotgbot.ChatMemberMember{User: member})
	client.onlyCall(t, "sendPhoto")
	fresh, err := captcha.GetCaptchaAttempt(42, chat.Id)
	if err != nil || fresh == nil || fresh.ID == old.ID {
		t.Fatalf("attempt after rejoin = (%+v, %v), want a fresh one", fresh, err)
	}
	if fresh.Attempts != 0 || fresh.RefreshCount != 0 || fresh.PreviousMessageID != 0 {
		t.Fatalf("fresh attempt = %+v, want nothing carried over from the old one", fresh)
	}
	if n, err := captcha.CountStoredMessagesForAttempt(fresh.ID); err != nil || n != 0 {
		t.Fatalf("stored messages of the fresh attempt = (%d, %v), want 0", n, err)
	}
	if users, err := captcha.GetMutedUsersForChat(chat.Id); err != nil || len(users) != 0 {
		t.Fatalf("scheduled unmutes after rejoin = (%+v, %v), want none", users, err)
	}
}

// A held member who leaves is reported "restricted" on both sides, with
// is_member turning false. The leave is handled: the challenge ends and its
// mute is lifted, so the deadline does not act on someone who left.
func TestHeldMemberLeavingEndsTheChallenge(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
	chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	member := gotgbot.User{Id: 42, FirstName: "Member"}
	d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadGreetings(d)

	leave := newChatMemberContext(bot, chat, member,
		gotgbot.ChatMemberRestricted{User: member, IsMember: true},
		gotgbot.ChatMemberRestricted{User: member, IsMember: false})
	if err := d.ProcessUpdate(bot, leave.Update, nil); err != nil {
		t.Fatalf("ProcessUpdate() error = %v", err)
	}
	assertDeleted(t, client, chat.Id, 123)
	assertCaptchaRows(t, attempt, 0)
	assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(chat.Id, 42))
}

// A member who leaves with an unmute still scheduled, such as a failure's
// 24-hour mute, and joins again is not unmuted by the unmute worker in the
// middle of the fresh challenge: the new challenge replaced the old schedule.
func TestRejoinAfterLeavingWithAScheduledUnmuteIsNotUnmutedMidChallenge(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Captcha Chat"}
	member := gotgbot.User{Id: 42, FirstName: "Member"}
	actor := gotgbot.User{Id: 777000, FirstName: "Telegram"}
	if err := captcha.SetCaptchaEnabled(chat.Id, chat.Title, true); err != nil {
		t.Fatalf("SetCaptchaEnabled() error = %v", err)
	}
	if err := captcha.CreateMutedUser(42, chat.Id, time.Now().Add(24*time.Hour)); err != nil {
		t.Fatalf("CreateMutedUser() error = %v", err)
	}
	t.Cleanup(func() {
		_ = captcha.DeleteCaptchaAttempt(42, chat.Id)
		_ = captcha.DeleteMutedUser(42, chat.Id)
	})
	d := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadGreetings(d)
	dispatch := func(from, to gotgbot.ChatMember) {
		t.Helper()
		if err := d.ProcessUpdate(bot, newChatMemberContext(bot, chat, actor, from, to).Update, nil); err != nil {
			t.Fatalf("ProcessUpdate() error = %v", err)
		}
	}

	dispatch(gotgbot.ChatMemberRestricted{User: member, IsMember: true}, gotgbot.ChatMemberLeft{User: member})
	dispatch(gotgbot.ChatMemberLeft{User: member}, gotgbot.ChatMemberMember{User: member})
	client.onlyCall(t, "sendPhoto")
	mutes := len(callsToChat(client, "restrictChatMember", chat.Id))

	// The old schedule would have come due.
	if err := db.DB.Model(&models.CaptchaMutedUsers{}).Where("chat_id = ?", chat.Id).
		Update("unmute_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("move unmute_at error = %v", err)
	}
	unmuteExpiredCaptchaUsers(context.Background(), bot)
	if calls := callsToChat(client, "restrictChatMember", chat.Id); len(calls) != mutes {
		t.Fatalf("restrictChatMember calls = %d, want %d: no unmute during the challenge", len(calls), mutes)
	}
	if fresh, err := captcha.GetCaptchaAttempt(42, chat.Id); err != nil || fresh == nil {
		t.Fatalf("attempt after rejoin = (%+v, %v), want the fresh challenge pending", fresh, err)
	}
}

// A leave handled after the member rejoined and got a new challenge does not
// end that challenge: a leave ends only challenges created before it.
func TestStaleLeaveDoesNotEndTheRejoinsChallenge(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
	chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	member := gotgbot.User{Id: 42, FirstName: "Member"}
	ctx := newChatMemberContext(bot, chat, member, gotgbot.ChatMemberMember{User: member}, gotgbot.ChatMemberLeft{User: member})
	ctx.ChatMember.Date = attempt.CreatedAt.Add(-time.Second).Unix()

	if err := greetingsModule.leftMember(bot, ctx); err != ext.EndGroups {
		t.Fatalf("leftMember() error = %v, want EndGroups", err)
	}
	if current, err := captcha.GetCaptchaAttemptByID(attempt.ID); err != nil || current == nil {
		t.Fatalf("attempt after a stale leave = (%+v, %v), want it still pending", current, err)
	}
	if got, want := memberCalls(client), (map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 0}); !reflect.DeepEqual(got, want) {
		t.Fatalf("member calls = %v, want none", got)
	}
	if calls := callsToChat(client, "deleteMessage", attempt.ChatID); len(calls) != 0 {
		t.Fatalf("deleteMessage calls = %d, want the prompt kept", len(calls))
	}
}

// A newcomer who left while held is "restricted" but not a member, and
// Telegram keeps the mute. At the deadline the failure action is skipped and
// the mute is lifted, so they are not muted when they come back.
func TestCaptchaFailureLiftsTheMuteOfAMemberWhoLeftHeld(t *testing.T) {
	for _, action := range []string{"kick", "ban", "mute"} {
		t.Run(action, func(t *testing.T) {
			client := newModuleBotClient()
			client.membersByUser = map[string]json.RawMessage{
				"42": json.RawMessage(`{"status":"restricted","is_member":false,"until_date":0,"user":{"id":42,"is_bot":false,"first_name":"Member"}}`),
			}
			bot := newModuleTestBot(client)
			attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)

			settled, applied, err := settleCaptchaAttempt(bot, attempt, captchaFailed(captchaFailedTimeout, action))
			if !settled || applied || err != nil {
				t.Fatalf("settleCaptchaAttempt() = (%v, %v, %v), want (true, false, nil)", settled, applied, err)
			}
			if got, want := memberCalls(client), (map[string]int{"unbanChatMember": 0, "banChatMember": 0, "restrictChatMember": 1}); !reflect.DeepEqual(got, want) {
				t.Fatalf("member calls = %v, want only the lift", got)
			}
			assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(attempt.ChatID, 42))
			if calls := client.callsFor("sendMessage"); len(calls) != 0 {
				t.Fatalf("sendMessage calls = %d, want no failure notice", len(calls))
			}
			assertCaptchaRows(t, attempt, 0)
		})
	}
}

// The unmute worker keeps the mute of a member whose challenge is pending,
// even when an unmute from before that challenge is due: the challenge's
// ending lifts the mute.
func TestUnmuteWorkerKeepsTheMuteOfAPendingChallenge(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
	if err := captcha.CreateMutedUser(42, attempt.ChatID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("CreateMutedUser() error = %v", err)
	}

	unmuteExpiredCaptchaUsers(context.Background(), bot)
	if calls := callsToChat(client, "restrictChatMember", attempt.ChatID); len(calls) != 0 {
		t.Fatalf("restrictChatMember calls = %d, want the member kept muted", len(calls))
	}
}

// A challenge a leave ended before its mute is not muted: the mute lands
// only while its attempt is pending, so it cannot outlive the leave's lift.
func TestCaptchaMuteForAnEndedChallengeIsNotApplied(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 0)
	chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	if err := endCaptchaOnLeave(bot, chat.Id, 42, time.Now().Add(time.Second), false); err != nil {
		t.Fatalf("endCaptchaOnLeave() error = %v", err)
	}
	lifts := len(callsToChat(client, "restrictChatMember", chat.Id))

	pending, err := muteForCaptcha(bot, &chat, attempt)
	if err != nil || pending {
		t.Fatalf("muteForCaptcha() = (%v, %v), want (false, nil) for an ended challenge", pending, err)
	}
	if calls := callsToChat(client, "restrictChatMember", chat.Id); len(calls) != lifts {
		t.Fatalf("restrictChatMember calls = %d, want %d: no mute after the leave's lift", len(calls), lifts)
	}
}

// The captcha lifts only its own mute. With no challenge and no scheduled
// unmute there is none, so a late lift (a leave's, the worker's) leaves the
// member's restriction, such as an admin's mute, alone.
func TestCaptchaLiftWithoutACaptchaMuteKeepsTheRestriction(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chatID := uniqueModuleChatID()

	if err := liftCaptchaMute(bot, chatID, 42); err != nil {
		t.Fatalf("liftCaptchaMute() error = %v", err)
	}
	if calls := callsToChat(client, "restrictChatMember", chatID); len(calls) != 0 {
		t.Fatalf("restrictChatMember calls = %d, want none", len(calls))
	}
}

// A joiner someone else restricted, such as an admin's mute that outlived a
// leave and a rejoin, still takes the challenge, and the pass puts that
// restriction back instead of lifting it to the chat defaults. A restriction
// too close to its end for Telegram to restore is lifted, and a mute the
// captcha imposed itself is never kept.
func TestCaptchaPassRestoresTheRestrictionTheJoinerHad(t *testing.T) {
	for _, tc := range []struct {
		name        string
		untilDate   int64
		captchaMute bool // an earlier captcha mute still has its scheduled unmute
		restored    bool
	}{
		{"timed admin mute", time.Now().Add(time.Hour).Unix(), false, true},
		{"admin mute without an end", 0, false, true},
		{"mute about to end", time.Now().Add(10 * time.Second).Unix(), false, false},
		{"earlier captcha mute", 0, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useRealLocales(t)
			client := newModuleBotClient()
			client.membersByUser = map[string]json.RawMessage{"42": json.RawMessage(fmt.Sprintf(
				`{"status":"restricted","is_member":true,"until_date":%d,"can_invite_users":true,"user":{"id":42,"is_bot":false,"first_name":"Member"}}`,
				tc.untilDate))}
			bot := newModuleTestBot(client)
			chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Captcha Chat"}
			if err := captcha.SetCaptchaEnabled(chat.Id, chat.Title, true); err != nil {
				t.Fatalf("SetCaptchaEnabled() error = %v", err)
			}
			t.Cleanup(func() {
				_ = captcha.DeleteCaptchaAttempt(42, chat.Id)
				_ = captcha.DeleteMutedUser(42, chat.Id)
			})
			if tc.captchaMute {
				if err := captcha.CreateMutedUser(42, chat.Id, time.Now().Add(24*time.Hour)); err != nil {
					t.Fatalf("CreateMutedUser() error = %v", err)
				}
			}

			if err := SendCaptcha(bot, newModuleMessageContext(bot, chat, gotgbot.User{Id: 777000, FirstName: "Telegram"}, "join"), 42, "Member"); err != nil {
				t.Fatalf("SendCaptcha() error = %v", err)
			}
			attempt, err := captcha.GetCaptchaAttempt(42, chat.Id)
			if err != nil || attempt == nil {
				t.Fatalf("GetCaptchaAttempt() = (%+v, %v), want the challenge", attempt, err)
			}
			mutes := len(callsToChat(client, "restrictChatMember", chat.Id))
			if settled, _, err := settleCaptchaAttempt(bot, attempt, captchaPassed(attempt.Answer, attempt.RefreshCount, "Member", 2)); !settled || err != nil {
				t.Fatalf("settleCaptchaAttempt(pass) = (%v, %v), want settled", settled, err)
			}

			calls := callsToChat(client, "restrictChatMember", chat.Id)
			if len(calls) != mutes+1 {
				t.Fatalf("restrictChatMember calls after the pass = %d, want one", len(calls)-mutes)
			}
			lift := calls[len(calls)-1]
			permissions, ok := lift.Params["permissions"].(gotgbot.ChatPermissions)
			if !ok {
				t.Fatalf("permissions param = %#v, want ChatPermissions", lift.Params["permissions"])
			}
			if !tc.restored {
				if !permissions.CanSendMessages {
					t.Fatalf("pass permissions = %+v, want the chat defaults", permissions)
				}
				return
			}
			if permissions.CanSendMessages || !permissions.CanInviteUsers {
				t.Fatalf("pass permissions = %+v, want the joiner's restriction back", permissions)
			}
			wantUntil := map[string]any{"use_independent_chat_permissions": true}
			if tc.untilDate != 0 {
				wantUntil["until_date"] = tc.untilDate
			} else if until, ok := lift.Params["until_date"]; ok {
				t.Fatalf("until_date = %v, want none for a restriction without an end", until)
			}
			assertParams(t, lift, wantUntil)
			var kept int64
			if err := db.DB.Model(&models.CaptchaKeptRestrictions{}).Where("chat_id = ?", chat.Id).Count(&kept).Error; err != nil || kept != 0 {
				t.Fatalf("kept restrictions after the pass = (%d, %v), want none", kept, err)
			}
		})
	}
}

// A failing challenge whose fallback unmute the worker ran before the
// 24-hour mute has no captcha hold left, so the restriction the member has by
// then is someone else's: the mute keeps it and puts it back when it ends.
func TestCaptchaFailureMuteAfterItsUnmuteKeepsTheRestriction(t *testing.T) {
	useRealLocales(t)
	client := newModuleBotClient()
	client.membersByUser = map[string]json.RawMessage{"42": json.RawMessage(
		`{"status":"restricted","is_member":true,"until_date":0,"can_invite_users":true,"user":{"id":42,"is_bot":false,"first_name":"Member"}}`)}
	bot := newModuleTestBot(client)
	attempt := pendingCaptchaAttempt(t, uniqueModuleChatID(), 123)
	if claimed, err := captcha.ReleaseCaptchaAttemptAtomic(attempt.ID, 42, attempt.ChatID); !claimed || err != nil {
		t.Fatalf("ReleaseCaptchaAttemptAtomic() = (%v, %v), want the deadline's claim", claimed, err)
	}
	if err := liftCaptchaMute(bot, attempt.ChatID, 42); err != nil {
		t.Fatalf("liftCaptchaMute() error = %v", err)
	}
	if _, applied, err := failCaptchaMember(bot, attempt, captchaFailed(captchaFailedTimeout, "mute")); !applied || err != nil {
		t.Fatalf("failCaptchaMember(mute) = (%v, %v), want the 24-hour mute", applied, err)
	}

	if err := db.DB.Model(&models.CaptchaMutedUsers{}).Where("chat_id = ?", attempt.ChatID).
		Update("unmute_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("move unmute_at error = %v", err)
	}
	unmuteExpiredCaptchaUsers(context.Background(), bot)
	calls := callsToChat(client, "restrictChatMember", attempt.ChatID)
	permissions, ok := calls[len(calls)-1].Params["permissions"].(gotgbot.ChatPermissions)
	if !ok || permissions.CanSendMessages || !permissions.CanInviteUsers {
		t.Fatalf("permissions after the 24-hour mute = %+v, want the member's restriction back", calls[len(calls)-1].Params["permissions"])
	}
}

// A cancelled unmute sweep stops, so a shutdown does not wait on its batch,
// and the due unmute stays for the next run.
func TestUnmuteSweepStopsWhenCancelled(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chatID := uniqueModuleChatID()
	if err := captcha.CreateMutedUser(42, chatID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("CreateMutedUser() error = %v", err)
	}
	t.Cleanup(func() { _ = captcha.DeleteMutedUser(42, chatID) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	unmuteExpiredCaptchaUsers(ctx, bot)
	if calls := callsToChat(client, "restrictChatMember", chatID); len(calls) != 0 {
		t.Fatalf("restrictChatMember calls = %d, want none after cancellation", len(calls))
	}
	if row, err := captcha.GetMutedUser(42, chatID); err != nil || row == nil {
		t.Fatalf("scheduled unmute = (%+v, %v), want it kept for the next run", row, err)
	}
}

// runCaptchaTimers lets captcha timers run, with no sweep, until the test
// ends. awaitCaptchaTimers blocks until every armed timer has fired and
// returned, so the deadline, not a sleep, decides what a test sees.
func runCaptchaTimers(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	captchaLifecycleMu.Lock()
	oldCtx, oldStop, oldDone := captchaLifecycleCtx, captchaLifecycleStop, captchaLifecycleDone
	captchaLifecycleCtx, captchaLifecycleStop, captchaLifecycleDone = ctx, cancel, false
	captchaLifecycleMu.Unlock()
	t.Cleanup(func() {
		cancel()
		captchaLifecycleWG.Wait()
		captchaLifecycleMu.Lock()
		captchaLifecycleCtx, captchaLifecycleStop, captchaLifecycleDone = oldCtx, oldStop, oldDone
		captchaLifecycleMu.Unlock()
	})
}

func awaitCaptchaTimers() { captchaLifecycleWG.Wait() }

// armedCaptchaAttempt stores a pending attempt with prompt 123 in a chat
// whose failure action is ban, due shortly, and arms its timer.
func armedCaptchaAttempt(t *testing.T, bot *gotgbot.Bot) *db.CaptchaAttempts {
	t.Helper()
	runCaptchaTimers(t)
	attempt := finalRoundCaptchaAttempt(t, uniqueModuleChatID(), 123)
	if err := captcha.SetCaptchaEnabled(attempt.ChatID, "Captcha Chat", true); err != nil {
		t.Fatalf("SetCaptchaEnabled() error = %v", err)
	}
	if err := captcha.SetCaptchaFailureAction(attempt.ChatID, "Captcha Chat", "ban"); err != nil {
		t.Fatalf("SetCaptchaFailureAction() error = %v", err)
	}
	if err := db.DB.Model(&db.CaptchaAttempts{}).Where("id = ?", attempt.ID).
		Update("expires_at", time.Now().Add(500*time.Millisecond)).Error; err != nil {
		t.Fatalf("move expires_at error = %v", err)
	}
	armed, err := captcha.GetCaptchaAttemptByID(attempt.ID)
	if err != nil || armed == nil {
		t.Fatalf("GetCaptchaAttemptByID() = (%+v, %v)", armed, err)
	}
	scheduleCaptchaTimeout(bot, armed)
	return armed
}

// refreshCaptcha taps Refresh on attempt's prompt as member 42 and returns
// the attempt as stored after it.
func refreshCaptcha(t *testing.T, bot *gotgbot.Bot, attempt *db.CaptchaAttempts) *db.CaptchaAttempts {
	t.Helper()
	chat := gotgbot.Chat{Id: attempt.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	data := encodeCallbackData("captcha_refresh", map[string]string{"a": fmt.Sprint(attempt.ID)})
	ctx := newModuleCallbackContext(bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, data)
	ctx.CallbackQuery.Message = gotgbot.Message{MessageId: attempt.MessageID, Date: 1, Chat: chat}
	if err := captchaModule.captchaRefreshCallback(bot, ctx); err != nil {
		t.Fatalf("captchaRefreshCallback() error = %v", err)
	}
	refreshed, err := captcha.GetCaptchaAttemptByID(attempt.ID)
	if err != nil || refreshed == nil || refreshed.RefreshCount != 1 || !refreshed.ExpiresAt.Equal(attempt.ExpiresAt) {
		t.Fatalf("attempt after refresh = (%+v, %v), want refreshed once with the same deadline", refreshed, err)
	}
	return refreshed
}

// deletedInChat lists the message ids deleted in chatID, in order.
func deletedInChat(client *moduleBotClient, chatID int64) []string {
	var ids []string
	for _, call := range callsToChat(client, "deleteMessage", chatID) {
		ids = append(ids, fmt.Sprint(call.Params["message_id"]))
	}
	return ids
}

// A refresh keeps the deadline, and the attempt's timer still fails it then:
// the chat's action is applied once, without a sweep, and the prompt removed
// is the refreshed one.
func TestCaptchaDeadlineHoldsAfterARefresh(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	armed := armedCaptchaAttempt(t, bot)
	refreshed := refreshCaptcha(t, bot, armed)

	awaitCaptchaTimers()
	assertParams(t, client.onlyCall(t, "banChatMember"), targetParams(armed.ChatID, 42))
	if got, want := deletedInChat(client, armed.ChatID), []string{"123", fmt.Sprint(refreshed.MessageID)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("deleted prompts = %v, want the old one at the refresh and the refreshed one at the deadline %v", got, want)
	}
	assertCaptchaRows(t, armed, 0)
}

// An attempt solved with the refreshed challenge is released, and its timer
// then does nothing.
func TestCaptchaSolvedAfterARefreshIsNotFailedAtTheDeadline(t *testing.T) {
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	armed := armedCaptchaAttempt(t, bot)
	refreshed := refreshCaptcha(t, bot, armed)
	chat := gotgbot.Chat{Id: armed.ChatID, Type: "supergroup", Title: "Captcha Chat"}
	data := encodeCallbackData("captcha_verify", map[string]string{"a": fmt.Sprint(armed.ID), "r": "1", "s": refreshed.Answer})
	ctx := newModuleCallbackContext(bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, data)
	ctx.CallbackQuery.Message = gotgbot.Message{MessageId: refreshed.MessageID, Date: 1, Chat: chat}
	if err := captchaModule.captchaVerifyCallback(bot, ctx); err != nil {
		t.Fatalf("captchaVerifyCallback() error = %v", err)
	}
	assertParams(t, client.onlyCall(t, "restrictChatMember"), targetParams(armed.ChatID, 42))
	deleted := deletedInChat(client, armed.ChatID)

	awaitCaptchaTimers()
	for _, method := range []string{"banChatMember", "unbanChatMember"} {
		if calls := client.callsFor(method); len(calls) != 0 {
			t.Fatalf("%s calls = %v, want none after the pass", method, calls)
		}
	}
	if got := deletedInChat(client, armed.ChatID); !reflect.DeepEqual(got, deleted) {
		t.Fatalf("deleted at the deadline = %v, want nothing beyond %v", got, deleted)
	}
	assertCaptchaRows(t, armed, 0)
}

// A timer whose attempt is gone, or whose deadline changed, does nothing.
func TestStaleCaptchaTimerDoesNothing(t *testing.T) {
	for _, tt := range []struct {
		name  string
		stale func(t *testing.T, attempt *db.CaptchaAttempts)
	}{
		{name: "attempt gone", stale: func(t *testing.T, attempt *db.CaptchaAttempts) {
			if err := captcha.DeleteCaptchaAttempt(42, attempt.ChatID); err != nil {
				t.Fatalf("DeleteCaptchaAttempt() error = %v", err)
			}
		}},
		{name: "deadline changed", stale: func(t *testing.T, attempt *db.CaptchaAttempts) {
			if err := db.DB.Model(&db.CaptchaAttempts{}).Where("id = ?", attempt.ID).
				Update("expires_at", attempt.ExpiresAt.Add(time.Hour)).Error; err != nil {
				t.Fatalf("move expires_at error = %v", err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			armed := armedCaptchaAttempt(t, bot)
			tt.stale(t, armed)

			awaitCaptchaTimers()
			for _, method := range []string{"banChatMember", "unbanChatMember", "restrictChatMember", "deleteMessage"} {
				if calls := client.callsFor(method); len(calls) != 0 {
					t.Fatalf("%s calls = %v, want none from a stale timer", method, calls)
				}
			}
		})
	}
}
