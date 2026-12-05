//go:build testtools

package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	"github.com/divkix/Alita_Robot/alita/config"
	"github.com/divkix/Alita_Robot/alita/db/aispam"
	"github.com/divkix/Alita_Robot/alita/db/approvals"
	"github.com/divkix/Alita_Robot/alita/db/captcha"
	"github.com/divkix/Alita_Robot/alita/db/lang"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
)

// GetAISpamStats reports the AI spam filter's counters. checked counts the
// checks that produced a verdict; shed and failed count the ones that did not.
func GetAISpamStats() (checked, deleted, kept, shed, failed int64) {
	return aispamChecked.Load(), aispamDeleted.Load(), aispamKept.Load(), aispamShed.Load(), aispamFailed.Load()
}

// DrainAISpamChecks is DrainAISpamChecksContext with a background context,
// for tests that wait for the checks they started.
func DrainAISpamChecks() {
	_ = DrainAISpamChecksContext(context.Background())
}

// withAISpamTestConfig points the module at a test key and target dump chat.
func withAISpamTestConfig(t *testing.T, apiKey string, globallyEnabled bool, messageDump int64) {
	t.Helper()

	previousKey, previousEnabled, previousDump := config.AppConfig.TypeSafeAPIKey, config.AppConfig.EnableAISpam, config.AppConfig.MessageDump
	config.AppConfig.TypeSafeAPIKey = apiKey
	config.AppConfig.EnableAISpam = globallyEnabled
	config.AppConfig.MessageDump = messageDump
	t.Cleanup(func() {
		config.AppConfig.TypeSafeAPIKey = previousKey
		config.AppConfig.EnableAISpam = previousEnabled
		config.AppConfig.MessageDump = previousDump
	})
}

// resetAISpamRuntime clears the module's process-wide state so each test sees
// only its own chats and breakers. The sender window lives in Redis under keys
// scoped to one chat and user, so it needs no reset; a test that wants a fresh
// process calls this and the window survives, which is the point of it.
func resetAISpamRuntime() {
	reopenAISpamQueue()

	aispamBreakers.mu.Lock()
	aispamBreakers.m = make(map[int64]*aispamBreaker)
	aispamBreakers.mu.Unlock()

	aispamDescriptions.mu.Lock()
	aispamDescriptions.entries = make(map[int64]aispamChatDescriptionEntry)
	aispamDescriptions.mu.Unlock()

	aispamChecked.Store(0)
	aispamDeleted.Store(0)
	aispamKept.Store(0)
	aispamShed.Store(0)
	aispamFailed.Store(0)
}

// reopenAISpamQueue reopens the queue after a drain, which deliberately leaves
// it shedding for the rest of a shutdown. Tests that send again in the same
// process need this; a shutting-down process never does. It also renews the
// context a drain past its deadline cancelled.
func reopenAISpamQueue() {
	aispamDraining.Store(false)
	aispamCtx, aispamCancel = context.WithCancel(context.Background())
}

// aispamMessageUpdate builds the update shape the watcher sees for a plain
// group text message. Tests that need another shape mutate the result.
func aispamMessageUpdate(chat gotgbot.Chat, from gotgbot.User, messageID int64, text string) *gotgbot.Update {
	return &gotgbot.Update{
		UpdateId: messageID,
		Message: &gotgbot.Message{
			MessageId: messageID,
			Date:      1,
			Chat:      chat,
			From:      &from,
			Text:      text,
		},
	}
}

func aispamProcessUpdate(t *testing.T, dispatcher *ext.Dispatcher, bot *gotgbot.Bot, chat gotgbot.Chat, from gotgbot.User, messageID int64, text string) {
	t.Helper()

	aispamProcessRawUpdate(t, dispatcher, bot, aispamMessageUpdate(chat, from, messageID, text))
}

func aispamProcessRawUpdate(t *testing.T, dispatcher *ext.Dispatcher, bot *gotgbot.Bot, update *gotgbot.Update) {
	t.Helper()

	if err := dispatcher.ProcessUpdate(bot, update, nil); err != nil {
		t.Fatalf("ProcessUpdate(%d) error = %v", update.UpdateId, err)
	}
}

// aispamAdminClient returns a client whose admin list contains user 42, which
// is what chat_status consults for admin checks.
func aispamAdminClient() *moduleBotClient {
	client := newModuleBotClient()
	client.responses["getChatAdministrators"] = []byte(
		`[` +
			`{"status":"administrator","user":{"id":999,"is_bot":true,"first_name":"Alita"},"can_delete_messages":true,"can_restrict_members":true},` +
			`{"status":"administrator","user":{"id":42,"is_bot":false,"first_name":"Admin"},"can_delete_messages":true,"can_restrict_members":true}` +
			`]`,
	)
	client.responses["getChatMember"] = []byte(`{"status":"administrator","user":{"id":42,"is_bot":false,"first_name":"Admin"},"can_delete_messages":true}`)
	return client
}

func aispamSendMessageCount(calls []moduleBotCall, chatID int64) int {
	count := 0
	for _, call := range calls {
		if fmt.Sprint(call.Params["chat_id"]) == fmt.Sprint(chatID) {
			count++
		}
	}
	return count
}

func TestCheckAISpamDeletesFlaggedMessageAndMirrorsIt(t *testing.T) {
	resetAISpamRuntime()
	const dumpChatID = -100999
	withAISpamTestConfig(t, "typesafe-test-key", true, dumpChatID)

	var requests atomic.Int64
	withAISpamJevServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if got := r.Header.Get("Authorization"); got != "Bearer typesafe-test-key" {
			t.Errorf("Authorization header = %q, want bearer key", got)
		}
		_, _ = fmt.Fprint(w, aispamDecisionBody(0.95, "scam"))
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Spam Chat"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)

	aispamProcessUpdate(t, dispatcher, bot, chat, gotgbot.User{Id: 42, FirstName: "Spammer"}, 501, "BUY CHEAP COINS NOW t.me/scam")
	DrainAISpamChecks()

	if got := requests.Load(); got != 1 {
		t.Fatalf("provider requests = %d, want 1", got)
	}

	deletes := client.callsFor("deleteMessage")
	if len(deletes) != 1 {
		t.Fatalf("deleteMessage calls = %d, want 1", len(deletes))
	}
	if got := fmt.Sprint(deletes[0].Params["message_id"]); got != "501" {
		t.Fatalf("deleteMessage message_id = %s, want 501", got)
	}
	if mirrors := aispamSendMessageCount(client.callsFor("sendMessage"), dumpChatID); mirrors != 1 {
		t.Fatalf("audit mirror messages = %d, want 1", mirrors)
	}

	checked, deleted, kept, shed, failed := GetAISpamStats()
	if checked != 1 || deleted != 1 || kept != 0 || shed != 0 || failed != 0 {
		t.Fatalf("stats = checked:%d deleted:%d kept:%d shed:%d failed:%d, want 1/1/0/0/0", checked, deleted, kept, shed, failed)
	}
}

func TestCheckAISpamKeepsMessageBelowThreshold(t *testing.T) {
	resetAISpamRuntime()
	withAISpamTestConfig(t, "typesafe-test-key", true, 0)

	withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, aispamDecisionBody(0.4, "none"))
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Chatty Chat"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)

	aispamProcessUpdate(t, dispatcher, bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, 502, "does anyone know a good pizza place")
	DrainAISpamChecks()

	if deletes := client.callsFor("deleteMessage"); len(deletes) != 0 {
		t.Fatalf("deleteMessage calls = %d, want 0", len(deletes))
	}

	checked, deleted, kept, _, _ := GetAISpamStats()
	if checked != 1 || deleted != 0 || kept != 1 {
		t.Fatalf("stats = checked:%d deleted:%d kept:%d, want 1/0/1", checked, deleted, kept)
	}
}

// The bar is the model's own read of the message, not the chat's setting: an
// English chat still receives posts written in other languages, and those are
// the ones Jev was not measured on.
func TestCheckAISpamThresholdFollowsMessageLanguage(t *testing.T) {
	for _, tt := range []struct {
		name          string
		chatLanguage  string
		messageAnswer string
		probability   float64
		deleted       bool
	}{
		{name: "english message keeps 0.79", chatLanguage: "en", messageAnswer: "english", probability: 0.79, deleted: false},
		{name: "english message deletes at 0.80", chatLanguage: "en", messageAnswer: "english", probability: 0.80, deleted: true},
		{name: "english message in a spanish chat deletes at 0.80", chatLanguage: "es", messageAnswer: "english", probability: 0.80, deleted: true},
		{name: "spanish message in an english chat keeps 0.89", chatLanguage: "en", messageAnswer: "other", probability: 0.89, deleted: false},
		{name: "spanish message deletes at 0.90", chatLanguage: "es", messageAnswer: "other", probability: 0.90, deleted: true},
		{name: "unreadable language keeps 0.89", chatLanguage: "en", messageAnswer: "", probability: 0.89, deleted: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetAISpamRuntime()
			withAISpamTestConfig(t, "typesafe-test-key", true, 0)

			withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = fmt.Fprint(w, aispamDecisionBodyLanguage(tt.probability, "promotion", tt.messageAnswer))
			})

			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Language Chat"}
			if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
				t.Fatalf("SetAISpamEnabled() error = %v", err)
			}
			if err := lang.ChangeGroupLanguage(chat.Id, tt.chatLanguage); err != nil {
				t.Fatalf("ChangeGroupLanguage() error = %v", err)
			}

			dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
			LoadAISpam(dispatcher)

			aispamProcessUpdate(t, dispatcher, bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, 503, "check out my channel t.me/promo")
			DrainAISpamChecks()

			deletes := client.callsFor("deleteMessage")
			if tt.deleted && len(deletes) != 1 {
				t.Fatalf("deleteMessage calls = %d, want 1", len(deletes))
			}
			if !tt.deleted && len(deletes) != 0 {
				t.Fatalf("deleteMessage calls = %d, want 0", len(deletes))
			}
		})
	}
}

// The sender window is what the filter remembers between messages, and it lives
// in Redis: a deploy, a restart or a second replica must not blind repetition
// detection. Clearing the process state stands in for all three.
func TestCheckAISpamSenderHistorySurvivesProcessReset(t *testing.T) {
	resetAISpamRuntime()
	withMiniredis(t)
	withAISpamTestConfig(t, "typesafe-test-key", true, 0)

	var (
		mu     sync.Mutex
		states []map[string]any
	)
	withAISpamJevServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			State map[string]any `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request body: %v", err)
		}
		mu.Lock()
		states = append(states, body.State)
		mu.Unlock()
		_, _ = fmt.Fprint(w, aispamDecisionBody(0.1, "none"))
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "History Chat"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)

	sender := gotgbot.User{Id: 42, FirstName: "Member"}
	aispamProcessUpdate(t, dispatcher, bot, chat, sender, 601, "first message about pizza")
	DrainAISpamChecks()

	resetAISpamRuntime()

	aispamProcessUpdate(t, dispatcher, bot, chat, sender, 602, "second message about pizza")
	DrainAISpamChecks()

	mu.Lock()
	defer mu.Unlock()
	if len(states) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(states))
	}
	if recent, ok := states[0]["recent_from_sender"]; ok {
		t.Fatalf("first check carried history %#v, want none: a check must not see its own message", recent)
	}
	recent, _ := states[1]["recent_from_sender"].([]any)
	if len(recent) != 1 || recent[0] != "first message about pizza" {
		t.Fatalf("second check recent_from_sender = %#v, want the first message", recent)
	}
	senderState, ok := states[1]["sender"].(map[string]any)
	if !ok {
		t.Fatalf("second check sender state = %#v, want an object", states[1]["sender"])
	}
	if got := senderState["messages_last_hour"]; got != float64(2) {
		t.Fatalf("second check messages_last_hour = %v, want 2", got)
	}
}

func TestCheckAISpamSkipsCarveOuts(t *testing.T) {
	for _, tt := range []struct {
		name    string
		text    string
		apiKey  string
		global  bool
		enable  bool
		prepare func(*moduleBotClient, gotgbot.Chat, int64)
		mutate  func(*gotgbot.Update)
	}{
		{
			name:   "filter disabled in chat",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: true,
		},
		{
			name:   "operator kill switch off",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: false,
			enable: true,
		},
		{
			name:   "no API key configured",
			text:   "BUY CHEAP COINS t.me/scam",
			global: true,
			enable: true,
		},
		{
			name:   "private chat",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: true,
			enable: true,
			mutate: func(update *gotgbot.Update) {
				update.Message.Chat.Type = "private"
			},
		},
		{
			name:   "channel post",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: true,
			enable: true,
			mutate: func(update *gotgbot.Update) {
				update.Message.From = nil
				update.Message.SenderChat = &gotgbot.Chat{Id: -100555, Type: "channel", Title: "Promo Channel"}
			},
		},
		{
			name:   "message without text",
			text:   "",
			apiKey: "typesafe-test-key",
			global: true,
			enable: true,
			mutate: func(update *gotgbot.Update) {
				update.Message.Photo = []gotgbot.PhotoSize{{FileId: "photo", Width: 1, Height: 1}}
			},
		},
		{
			name:   "sender is solving captcha",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: true,
			enable: true,
			prepare: func(_ *moduleBotClient, chat gotgbot.Chat, userID int64) {
				if _, err := captcha.CreateCaptchaAttemptPreMessage(userID, chat.Id, "7", 5); err != nil {
					t.Fatalf("CreateCaptchaAttemptPreMessage() error = %v", err)
				}
			},
		},
		{
			name:   "sender is admin",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: true,
			enable: true,
			prepare: func(client *moduleBotClient, _ gotgbot.Chat, _ int64) {
				client.responses["getChatAdministrators"] = []byte(
					`[` +
						`{"status":"administrator","user":{"id":999,"is_bot":true,"first_name":"Alita"},"can_delete_messages":true},` +
						`{"status":"administrator","user":{"id":42,"is_bot":false,"first_name":"Admin"},"can_delete_messages":true}` +
						`]`,
				)
			},
		},
		{
			name:   "sender is approved",
			text:   "BUY CHEAP COINS t.me/scam",
			apiKey: "typesafe-test-key",
			global: true,
			enable: true,
			prepare: func(_ *moduleBotClient, chat gotgbot.Chat, userID int64) {
				if err := approvals.AddApprovedUser(chat.Id, userID, userID, "test"); err != nil {
					t.Fatalf("AddApprovedUser() error = %v", err)
				}
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetAISpamRuntime()
			withAISpamTestConfig(t, tt.apiKey, tt.global, 0)

			var requests atomic.Int64
			withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				_, _ = fmt.Fprint(w, aispamDecisionBody(0.99, "scam"))
			})

			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Carve Out Chat"}
			user := gotgbot.User{Id: 42, FirstName: "Member"}
			if tt.enable {
				if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
					t.Fatalf("SetAISpamEnabled() error = %v", err)
				}
			}
			if tt.prepare != nil {
				tt.prepare(client, chat, user.Id)
			}

			dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
			LoadAISpam(dispatcher)

			update := aispamMessageUpdate(chat, user, 504, tt.text)
			if tt.mutate != nil {
				tt.mutate(update)
			}
			aispamProcessRawUpdate(t, dispatcher, bot, update)
			DrainAISpamChecks()

			if got := requests.Load(); got != 0 {
				t.Fatalf("provider requests = %d, want 0", got)
			}
			if deletes := client.callsFor("deleteMessage"); len(deletes) != 0 {
				t.Fatalf("deleteMessage calls = %d, want 0", len(deletes))
			}
		})
	}
}

func TestAISpamCarvedOutSeesAttemptCreatedAfterCachedNoPending(t *testing.T) {
	cache.SetupTestMemoryMarshaler(t)
	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chatID := uniqueModuleChatID()
	const userID int64 = 42

	// The first check caches "no pending attempt" for the chat.
	if aispamCarvedOut(bot, nil, chatID, userID) {
		t.Fatal("aispamCarvedOut() = true for a plain member with no attempt, want false")
	}

	if _, err := captcha.CreateCaptchaAttemptPreMessage(userID, chatID, "7", 5); err != nil {
		t.Fatalf("CreateCaptchaAttemptPreMessage() error = %v", err)
	}
	if !aispamCarvedOut(bot, nil, chatID, userID) {
		t.Fatal("aispamCarvedOut() = false for a member solving a captcha, want true")
	}
}

func TestCheckAISpamCommandCarveOut(t *testing.T) {
	for _, tt := range []struct {
		name      string
		text      string
		judged    bool
		messageID int64
	}{
		{name: "bare command", text: "/help", judged: false, messageID: 506},
		{name: "command for this bot", text: "/help@AlitaTestBot", judged: false, messageID: 507},
		{name: "command for another bot", text: "/promo@SomeOtherBot buy now", judged: true, messageID: 508},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetAISpamRuntime()
			withAISpamTestConfig(t, "typesafe-test-key", true, 0)

			var requests atomic.Int64
			withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				_, _ = fmt.Fprint(w, aispamDecisionBody(0.99, "promotion"))
			})

			client := newModuleBotClient()
			bot := newModuleTestBot(client)
			chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Command Chat"}
			if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
				t.Fatalf("SetAISpamEnabled() error = %v", err)
			}

			dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
			LoadAISpam(dispatcher)

			aispamProcessUpdate(t, dispatcher, bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, tt.messageID, tt.text)
			DrainAISpamChecks()

			wantRequests := int64(0)
			if tt.judged {
				wantRequests = 1
			}
			if got := requests.Load(); got != wantRequests {
				t.Fatalf("provider requests = %d, want %d", got, wantRequests)
			}
			if got := len(client.callsFor("deleteMessage")); int64(got) != wantRequests {
				t.Fatalf("deleteMessage calls = %d, want %d", got, wantRequests)
			}
		})
	}
}

func TestCheckAISpamFailsOpenOnProviderErrors(t *testing.T) {
	resetAISpamRuntime()
	withAISpamTestConfig(t, "typesafe-test-key", true, 0)

	withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusInternalServerError)
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Broken Provider Chat"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)

	aispamProcessUpdate(t, dispatcher, bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, 505, "BUY CHEAP COINS t.me/scam")
	DrainAISpamChecks()

	if deletes := client.callsFor("deleteMessage"); len(deletes) != 0 {
		t.Fatalf("deleteMessage calls = %d, want 0 (fail open)", len(deletes))
	}
	if !aispam.IsAISpamEnabledContext(t.Context(), chat.Id) {
		t.Fatal("a provider error disabled the chat's filter")
	}
	_, _, _, _, failed := GetAISpamStats()
	if failed != 1 {
		t.Fatalf("failed checks = %d, want 1", failed)
	}
}

// TestAISpamDrainContextCancelsAndWaitsAtDeadline pins the shutdown contract:
// at its deadline the drain cancels the provider call still in flight and
// returns only once that check has ended, so no later phase runs under it. The
// cancelled check counts as shed, not as a provider failure, and the queue
// stays shedding.
func TestAISpamDrainContextCancelsAndWaitsAtDeadline(t *testing.T) {
	resetAISpamRuntime()
	t.Cleanup(resetAISpamRuntime)
	withAISpamTestConfig(t, "typesafe-test-key", true, 0)

	entered := make(chan struct{})
	release := make(chan struct{})
	var enteredOnce, releaseOnce sync.Once
	releaseCheck := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseCheck()

	withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
		enteredOnce.Do(func() { close(entered) })
		<-release
		_, _ = fmt.Fprint(w, aispamDecisionBody(0.1, "none"))
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Drain Chat"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)
	aispamProcessUpdate(t, dispatcher, bot, chat, gotgbot.User{Id: 42, FirstName: "Member"}, 901, "BUY CHEAP COINS t.me/scam")

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the check never reached the provider")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := DrainAISpamChecksContext(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("DrainAISpamChecksContext() error = %v, want context deadline exceeded", err)
	}
	// The stats are written when the check ends, so they are final here
	// only if the drain waited for it.
	if checked, _, _, shed, failed := GetAISpamStats(); checked != 0 || shed != 1 || failed != 0 {
		t.Fatalf("stats when the drain returned = checked:%d shed:%d failed:%d, want 0/1/0", checked, shed, failed)
	}
	if !aispamDraining.Load() {
		t.Fatal("the drain reopened the queue: a check enqueued after it would not be waited for")
	}
}

func TestAISpamBreakerPausesChatAfterRepeatedFailures(t *testing.T) {
	resetAISpamRuntime()
	withAISpamTestConfig(t, "typesafe-test-key", true, 0)

	var requests atomic.Int64
	withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		// A backoff longer than the client is willing to wait drops the retry,
		// so each check costs exactly one request.
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusInternalServerError)
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Breaker Chat"}
	user := gotgbot.User{Id: 42, FirstName: "Member"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)

	for i := range aispamBreakerFailures {
		aispamProcessUpdate(t, dispatcher, bot, chat, user, int64(700+i), fmt.Sprintf("BUY CHEAP COINS %d", i))
	}
	DrainAISpamChecks()

	if got := requests.Load(); got != aispamBreakerFailures {
		t.Fatalf("provider requests = %d, want %d", got, aispamBreakerFailures)
	}
	if !aispamBreakerPaused(chat.Id) {
		t.Fatal("breaker did not pause the chat")
	}
	// The notice fires once per trip, so a further failure must not ask for one.
	if aispamBreakerRecordFailure(chat.Id) {
		t.Fatal("breaker asked for a second notice in the same pause")
	}

	// The drain leaves the queue shedding; reopen it so the paused breaker, not
	// the drain, is what keeps the provider from being called.
	reopenAISpamQueue()
	aispamProcessUpdate(t, dispatcher, bot, chat, user, 799, "BUY CHEAP COINS AGAIN")
	DrainAISpamChecks()

	if got := requests.Load(); got != aispamBreakerFailures {
		t.Fatalf("provider requests = %d, want %d (paused chat must not call the provider)", got, aispamBreakerFailures)
	}
}

func TestAISpamBreakerResumesAfterCooldown(t *testing.T) {
	resetAISpamRuntime()
	withAISpamTestConfig(t, "typesafe-test-key", true, 0)

	// The breaker reads its own clock; the test moves it instead of sleeping
	// out the cooldown. Set before LoadAISpam so the checks never race it.
	var elapsed atomic.Int64
	previousNow := aispamBreakerNow
	aispamBreakerNow = func() time.Time { return time.Now().Add(time.Duration(elapsed.Load())) }
	t.Cleanup(func() { aispamBreakerNow = previousNow })

	var fail atomic.Bool
	fail.Store(true)
	var requests atomic.Int64
	withAISpamJevServer(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if fail.Load() {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprint(w, aispamDecisionBody(0.99, "scam"))
	})

	client := newModuleBotClient()
	bot := newModuleTestBot(client)
	chat := gotgbot.Chat{Id: uniqueModuleChatID(), Type: "supergroup", Title: "Recovering Chat"}
	user := gotgbot.User{Id: 42, FirstName: "Member"}
	if err := aispam.SetAISpamEnabled(chat.Id, true); err != nil {
		t.Fatalf("SetAISpamEnabled() error = %v", err)
	}

	dispatcher := ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1})
	LoadAISpam(dispatcher)

	for i := range aispamBreakerFailures {
		aispamProcessUpdate(t, dispatcher, bot, chat, user, int64(800+i), fmt.Sprintf("BUY CHEAP COINS %d", i))
	}
	DrainAISpamChecks()

	if !aispamBreakerPaused(chat.Id) {
		t.Fatal("breaker did not pause the chat")
	}

	elapsed.Store(int64(aispamBreakerCooldown / 2))
	if !aispamBreakerPaused(chat.Id) {
		t.Fatal("breaker resumed before its cooldown elapsed")
	}
	elapsed.Store(int64(aispamBreakerCooldown))
	fail.Store(false)

	// The first drain leaves the queue shedding; reopen it so the resumed checks
	// are queued rather than shed.
	reopenAISpamQueue()
	aispamProcessUpdate(t, dispatcher, bot, chat, user, 899, "BUY CHEAP COINS AFTER COOLDOWN")
	DrainAISpamChecks()

	if aispamBreakerPaused(chat.Id) {
		t.Fatal("breaker stayed paused after its cooldown elapsed")
	}
	if got := requests.Load(); got != aispamBreakerFailures+1 {
		t.Fatalf("provider requests = %d, want %d (checks must resume after the cooldown)", got, aispamBreakerFailures+1)
	}
	if deletes := client.callsFor("deleteMessage"); len(deletes) != 1 {
		t.Fatalf("deleteMessage calls = %d, want 1", len(deletes))
	}
}

// TestAISpamIsReachableFromHelp pins the user-visible integration: a watcher
// alone does not put a module in the /help menu, and the name an admin types
// must resolve to the module's own page rather than the main help.
func TestAISpamIsReachableFromHelp(t *testing.T) {
	registry := DefaultHelpRegistry()
	previousEnabled := registry.isEnabled(aispamModule.moduleName)
	t.Cleanup(func() {
		registry.setEnabled(aispamModule.moduleName, previousEnabled)
	})

	loadModuleByName(t, "AISpam", ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1}))

	var button bool
	for _, row := range initHelpButtonsFrom(registry, "en").InlineKeyboard {
		for _, each := range row {
			button = button || each.Text == aispamModule.moduleName
		}
	}
	if !button {
		t.Fatalf("%s is missing from the /help menu", aispamModule.moduleName)
	}

	if got := getModuleNameFromAltName("aispam", registry); got != aispamModule.moduleName {
		t.Fatalf("/help aispam resolves to %q, want %q", got, aispamModule.moduleName)
	}
}
