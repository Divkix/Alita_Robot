package chat_status

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/approvals"
)

func skipIfNoDb(t *testing.T) {
	t.Helper()
	if db.DB == nil {
		t.Skip("requires database connection")
	}
}

func TestIsApproved(t *testing.T) {
	skipIfNoDb(t)

	chatID := int64(-999999999900000)

	t.Cleanup(func() {
		_ = approvals.RemoveAllApprovedUsers(chatID)
	})

	got := IsApproved(nil, chatID, 1001)
	if got != false {
		t.Fatalf("IsApproved(nil, chat, unapproved) = %v, want false", got)
	}

	if err := approvals.AddApprovedUser(chatID, 1001, 1, "test"); err != nil {
		t.Fatalf("AddApprovedUser() error = %v", err)
	}
	got = IsApproved(nil, chatID, 1001)
	if got != true {
		t.Fatalf("IsApproved(nil, chat, approved) = %v, want true", got)
	}
}

func TestGetMessageLinkFromMessageId(t *testing.T) {
	t.Parallel()

	t.Run("supergroup without username", func(t *testing.T) {
		t.Parallel()
		chat := &gotgbot.Chat{
			Id:       -1001234567890,
			Username: "",
		}
		link := GetMessageLinkFromMessageId(chat, 42)
		expected := "https://t.me/c/1234567890/42"
		if link != expected {
			t.Fatalf("expected %q, got %q", expected, link)
		}
	})

	t.Run("supergroup with username", func(t *testing.T) {
		t.Parallel()
		chat := &gotgbot.Chat{
			Id:       -1001234567890,
			Username: "mychannel",
		}
		link := GetMessageLinkFromMessageId(chat, 10)
		expected := "https://t.me/mychannel/10"
		if link != expected {
			t.Fatalf("expected %q, got %q", expected, link)
		}
	})

	// Callers skip the link on "": a private chat's messages have none.
	t.Run("private chat has no link", func(t *testing.T) {
		t.Parallel()
		for _, chat := range []*gotgbot.Chat{nil, {Id: 1234567890, Username: "someone"}} {
			if link := GetMessageLinkFromMessageId(chat, 42); link != "" {
				t.Fatalf("GetMessageLinkFromMessageId(%+v) = %q, want no link", chat, link)
			}
		}
	})
}

func TestExtractJoinLeftStatusChange(t *testing.T) {
	t.Parallel()

	// A held member keeps the "restricted" status across a leave and a
	// rejoin; only is_member tells the events apart.
	for _, tc := range []struct {
		name                     string
		chatType                 string
		old, new                 gotgbot.ChatMember
		wantWasMember, wantIsMem bool
	}{
		{"join", "supergroup", gotgbot.ChatMemberLeft{}, gotgbot.ChatMemberMember{}, false, true},
		{"leave", "supergroup", gotgbot.ChatMemberMember{}, gotgbot.ChatMemberLeft{}, true, false},
		{"channel is ignored", "channel", gotgbot.ChatMemberLeft{}, gotgbot.ChatMemberMember{}, false, false},
		{"no status change", "supergroup", gotgbot.ChatMemberMember{}, gotgbot.ChatMemberMember{}, true, true},
		{"restricted member leaves", "supergroup", gotgbot.ChatMemberRestricted{IsMember: true}, gotgbot.ChatMemberRestricted{IsMember: false}, true, false},
		{"restricted user rejoins", "supergroup", gotgbot.ChatMemberRestricted{IsMember: false}, gotgbot.ChatMemberRestricted{IsMember: true}, false, true},
		{"restriction changes in the chat", "supergroup", gotgbot.ChatMemberRestricted{IsMember: true}, gotgbot.ChatMemberRestricted{IsMember: true}, true, true},
		{"member is restricted", "supergroup", gotgbot.ChatMemberMember{}, gotgbot.ChatMemberRestricted{IsMember: true}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			u := &gotgbot.ChatMemberUpdated{Chat: gotgbot.Chat{Type: tc.chatType}, OldChatMember: tc.old, NewChatMember: tc.new}
			wasMember, isMember := ExtractJoinLeftStatusChange(u)
			if wasMember != tc.wantWasMember || isMember != tc.wantIsMem {
				t.Fatalf("ExtractJoinLeftStatusChange() = (%v, %v), want (%v, %v)", wasMember, isMember, tc.wantWasMember, tc.wantIsMem)
			}
		})
	}
}

func TestExtractAdminUpdateStatusChange(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		chatType string
		old, new gotgbot.ChatMember
		want     bool
	}{
		{"promotion", "supergroup", gotgbot.ChatMemberMember{}, gotgbot.ChatMemberAdministrator{}, true},
		{"demotion", "supergroup", gotgbot.ChatMemberAdministrator{}, gotgbot.ChatMemberMember{}, true},
		{"channel is ignored", "channel", gotgbot.ChatMemberMember{}, gotgbot.ChatMemberAdministrator{}, false},
		{"member leaves", "supergroup", gotgbot.ChatMemberMember{}, gotgbot.ChatMemberLeft{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			u := &gotgbot.ChatMemberUpdated{Chat: gotgbot.Chat{Type: tc.chatType}, OldChatMember: tc.old, NewChatMember: tc.new}
			if got := ExtractAdminUpdateStatusChange(u); got != tc.want {
				t.Fatalf("ExtractAdminUpdateStatusChange() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsBotAdminUsesCacheAndStatus(t *testing.T) {
	chat := &gotgbot.Chat{Id: -1001, Type: "supergroup", Title: "Permission Chat"}

	adminBot := newChatStatusBot(999)
	adminCtx := makeCtxForBot(adminBot, "supergroup")
	if !IsBotAdmin(adminBot, adminCtx, chat) {
		t.Error("IsBotAdmin(adminBot) = false, want true for administrator status")
	}

	memberBot := &gotgbot.Bot{
		Token:     "100:test",
		BotClient: chatStatusBotClient{},
		User:      gotgbot.User{Id: 100, IsBot: true, FirstName: "MemberBot"},
	}
	memberCtx := makeCtxForBot(memberBot, "supergroup")
	if IsBotAdmin(memberBot, memberCtx, chat) {
		t.Error("IsBotAdmin(memberBot) = true, want false for member status")
	}

	privateChat := &gotgbot.Chat{Id: 42, Type: "private"}
	privateCtx := makeCtxForBot(memberBot, "private")
	if !IsBotAdmin(memberBot, privateCtx, privateChat) {
		t.Error("IsBotAdmin(private chat) = false, want true (private always true)")
	}
}

func TestCanInviteAnswered(t *testing.T) {
	chat := &gotgbot.Chat{Id: -1001, Type: "supergroup", Title: "Permission Chat"}
	publicChat := &gotgbot.Chat{Id: -1001, Type: "supergroup", Username: "public_group"}
	ctx := makeCtxWithMessage("supergroup")
	sender := func(id int64) *gotgbot.Message { return &gotgbot.Message{From: &gotgbot.User{Id: id}} }

	tests := []struct {
		name string
		bot  *gotgbot.Bot
		ctx  *ext.Context
		chat *gotgbot.Chat
		msg  *gotgbot.Message
		want bool
	}{
		{"no chat", newChatStatusBot(999), nil, nil, nil, false},
		{"public chat needs no rights", newChatStatusBot(999), nil, publicChat, nil, true},
		{"bot without invite right", newChatStatusBot(998), ctx, chat, sender(10), false},
		{"message without sender", newChatStatusBot(999), ctx, chat, &gotgbot.Message{}, false},
		{"admin with invite right", newChatStatusBot(999), ctx, chat, sender(10), true},
		{"admin without invite right", newChatStatusBot(999), ctx, chat, sender(11), false},
		{"owner", newChatStatusBot(999), ctx, chat, sender(12), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			allowed, answered := CanInviteAnswered(tt.bot, tt.ctx, tt.chat, tt.msg)
			if allowed != tt.want || answered {
				t.Fatalf("CanInviteAnswered() = (%v, %v), want (%v, false)", allowed, answered, tt.want)
			}
		})
	}
}

func makeCtxForBot(b *gotgbot.Bot, chatType string) *ext.Context {
	msg := &gotgbot.Message{
		MessageId: 200,
		Date:      1,
		Chat:      gotgbot.Chat{Id: -1001, Type: chatType, Title: "Permission Chat"},
		From:      &gotgbot.User{Id: 42, FirstName: "Member"},
	}
	return ext.NewContext(b, &gotgbot.Update{Message: msg}, nil)
}
