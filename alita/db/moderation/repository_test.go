package moderation

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/models"
)

var lastEventChat atomic.Int64

// newEventChat returns a chat id no other test uses, so one test's rows never
// reach another's assertions. Back-to-back clock reads can repeat, so the id
// comes from a counter seeded once from the clock.
func newEventChat() int64 {
	lastEventChat.CompareAndSwap(0, time.Now().UnixNano())
	return lastEventChat.Add(1)
}

// deleteEventsFor removes a test chat's rows when the test ends.
func deleteEventsFor(t *testing.T, chatID int64) {
	t.Helper()
	t.Cleanup(func() {
		if err := db.DB.Where("chat_id = ?", chatID).Delete(&models.ModerationEvent{}).Error; err != nil {
			t.Errorf("delete events of chat %d: %v", chatID, err)
		}
	})
}

func recordEvent(t *testing.T, ev models.ModerationEvent) {
	t.Helper()
	if err := Record(ev); err != nil {
		t.Fatalf("Record(%+v) error = %v", ev, err)
	}
}

func eventsForChat(t *testing.T, chatID int64) []models.ModerationEvent {
	t.Helper()
	var rows []models.ModerationEvent
	if err := db.DB.Where("chat_id = ?", chatID).Order("id").Find(&rows).Error; err != nil {
		t.Fatalf("load events of chat %d: %v", chatID, err)
	}
	return rows
}

// assertUTCOffset proves Record wrote a UTC instant: SQLite stores the offset
// it was given, so the value read back carries it. PostgreSQL normalises a
// timestamptz on storage and returns it in the session zone, which says
// nothing about what Record wrote, so the check applies to SQLite alone.
func assertUTCOffset(t *testing.T, got time.Time) {
	t.Helper()
	if db.DB.Name() != "sqlite" {
		return
	}
	if _, offset := got.Zone(); offset != 0 {
		t.Fatalf("timestamp %v has UTC offset %d, want 0", got, offset)
	}
}

func TestRecordRoundTripsTheEvent(t *testing.T) {
	chatID := newEventChat()
	deleteEventsFor(t, chatID)
	want := models.ModerationEvent{
		ChatId:       chatID,
		ActorId:      77,
		TargetUserId: 42,
		Action:       models.ModerationActionBan,
		Reason:       "spam",
		CreatedAt:    time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	}

	recordEvent(t, want)

	rows := eventsForChat(t, chatID)
	if len(rows) != 1 {
		t.Fatalf("stored events = %d, want 1", len(rows))
	}
	got := rows[0]
	if got.ID == 0 {
		t.Fatal("stored event has no id")
	}
	if got.ChatId != want.ChatId || got.ActorId != want.ActorId || got.TargetUserId != want.TargetUserId ||
		got.Action != want.Action || got.Reason != want.Reason {
		t.Fatalf("stored event = %+v, want %+v", got, want)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("created_at = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
	assertUTCOffset(t, got.CreatedAt)
}

func TestRecordStampsAMissingTimestampInUTC(t *testing.T) {
	chatID := newEventChat()
	deleteEventsFor(t, chatID)
	before := time.Now().UTC()

	recordEvent(t, models.ModerationEvent{
		ChatId:       chatID,
		ActorId:      77,
		TargetUserId: 42,
		Action:       models.ModerationActionKick,
	})

	rows := eventsForChat(t, chatID)
	if len(rows) != 1 {
		t.Fatalf("stored events = %d, want 1", len(rows))
	}
	got := rows[0].CreatedAt
	if got.Before(before.Add(-time.Second)) || got.After(before.Add(time.Minute)) {
		t.Fatalf("created_at = %v, want the record time around %v", got, before)
	}
	assertUTCOffset(t, got)
}

func TestRecordBoundsTheReasonAtARuneBoundary(t *testing.T) {
	chatID := newEventChat()
	deleteEventsFor(t, chatID)
	recordEvent(t, models.ModerationEvent{
		ChatId:       chatID,
		ActorId:      77,
		TargetUserId: 42,
		Action:       models.ModerationActionMute,
		Reason:       strings.Repeat("é", models.MaxModerationReasonRunes+1),
	})

	rows := eventsForChat(t, chatID)
	if len(rows) != 1 {
		t.Fatalf("stored events = %d, want 1", len(rows))
	}
	if want := strings.Repeat("é", models.MaxModerationReasonRunes); rows[0].Reason != want {
		t.Fatalf("stored reason is %d runes, want the first %d whole runes",
			utf8.RuneCountInString(rows[0].Reason), models.MaxModerationReasonRunes)
	}
	if !utf8.ValidString(rows[0].Reason) {
		t.Fatal("stored reason is not valid UTF-8")
	}
}

func TestListForChatReturnsNewestFirstInsideTheCutoff(t *testing.T) {
	chatID := newEventChat()
	otherChatID := newEventChat()
	deleteEventsFor(t, chatID)
	deleteEventsFor(t, otherChatID)
	now := time.Now().UTC()
	for _, ev := range []models.ModerationEvent{
		{ChatId: chatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionBan, CreatedAt: now.Add(-48 * time.Hour)},
		{ChatId: chatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionKick, CreatedAt: now.Add(-2 * time.Hour)},
		{ChatId: chatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionMute, CreatedAt: now.Add(-time.Hour)},
		{ChatId: otherChatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionBan, CreatedAt: now.Add(-time.Hour)},
	} {
		recordEvent(t, ev)
	}

	rows, err := ListForChat(chatID, now.Add(-24*time.Hour), 0)
	if err != nil {
		t.Fatalf("ListForChat() error = %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("ListForChat() returned %d events, want the 2 inside the cutoff", len(rows))
	}
	if rows[0].Action != models.ModerationActionMute || rows[1].Action != models.ModerationActionKick {
		t.Fatalf("ListForChat() order = %q, %q, want newest first", rows[0].Action, rows[1].Action)
	}
	for _, row := range rows {
		if row.ChatId != chatID {
			t.Fatalf("ListForChat() returned an event of chat %d, want only %d", row.ChatId, chatID)
		}
	}

	limited, err := ListForChat(chatID, now.Add(-24*time.Hour), 1)
	if err != nil {
		t.Fatalf("ListForChat(limit 1) error = %v", err)
	}
	if len(limited) != 1 || limited[0].Action != models.ModerationActionMute {
		t.Fatalf("ListForChat(limit 1) = %+v, want only the newest event", limited)
	}
}

func TestListForTargetReturnsNewestFirstInsideTheCutoff(t *testing.T) {
	target := int64(424242)
	otherTarget := int64(434343)
	firstChatID := newEventChat()
	secondChatID := newEventChat()
	deleteEventsFor(t, firstChatID)
	deleteEventsFor(t, secondChatID)
	now := time.Now().UTC()
	for _, ev := range []models.ModerationEvent{
		{ChatId: firstChatID, ActorId: 1, TargetUserId: target, Action: models.ModerationActionBan, CreatedAt: now.Add(-48 * time.Hour)},
		{ChatId: secondChatID, ActorId: 1, TargetUserId: target, Action: models.ModerationActionKick, CreatedAt: now.Add(-2 * time.Hour)},
		{ChatId: firstChatID, ActorId: 1, TargetUserId: target, Action: models.ModerationActionMute, CreatedAt: now.Add(-time.Hour)},
		{ChatId: secondChatID, ActorId: 1, TargetUserId: otherTarget, Action: models.ModerationActionBan, CreatedAt: now.Add(-time.Hour)},
	} {
		recordEvent(t, ev)
	}

	rows, err := ListForTarget(target, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("ListForTarget() error = %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("ListForTarget() returned %d events, want the 2 inside the cutoff", len(rows))
	}
	if rows[0].ChatId != firstChatID || rows[0].Action != models.ModerationActionMute {
		t.Fatalf("ListForTarget() first row = %+v, want the newest event of the first chat", rows[0])
	}
	if rows[1].ChatId != secondChatID || rows[1].Action != models.ModerationActionKick {
		t.Fatalf("ListForTarget() second row = %+v, want the older event of the second chat", rows[1])
	}
	for _, row := range rows {
		if row.TargetUserId != target {
			t.Fatalf("ListForTarget() returned target %d, want only %d", row.TargetUserId, target)
		}
	}
}

// CountForChat is what the digest reports: the number of actions in the
// window and the action that happened most often, ties settled by name.
func TestCountForChatCountsInsideTheWindowAndPicksTheTopAction(t *testing.T) {
	chatID := newEventChat()
	otherChatID := newEventChat()
	deleteEventsFor(t, chatID)
	deleteEventsFor(t, otherChatID)
	now := time.Now().UTC()
	from := now.Add(-7 * 24 * time.Hour)
	for _, ev := range []models.ModerationEvent{
		{ChatId: chatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionBan, CreatedAt: from.Add(-time.Hour)},
		{ChatId: chatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionBan, CreatedAt: from},
		{ChatId: chatID, ActorId: 1, TargetUserId: 43, Action: models.ModerationActionBan, CreatedAt: now.Add(-time.Hour)},
		{ChatId: chatID, ActorId: 1, TargetUserId: 44, Action: models.ModerationActionMute, CreatedAt: now.Add(-time.Minute)},
		{ChatId: otherChatID, ActorId: 1, TargetUserId: 42, Action: models.ModerationActionKick, CreatedAt: now.Add(-time.Hour)},
	} {
		recordEvent(t, ev)
	}

	total, topAction, err := CountForChat(chatID, from, now)
	if err != nil {
		t.Fatalf("CountForChat() error = %v", err)
	}
	if total != 3 {
		t.Fatalf("CountForChat() total = %d, want 3 inside [from, to)", total)
	}
	if topAction != models.ModerationActionBan {
		t.Fatalf("CountForChat() top action = %q, want %q", topAction, models.ModerationActionBan)
	}

	total, topAction, err = CountForChat(otherChatID, from, now)
	if err != nil {
		t.Fatalf("CountForChat(other) error = %v", err)
	}
	if total != 1 || topAction != models.ModerationActionKick {
		t.Fatalf("CountForChat(other) = %d, %q, want 1 kick", total, topAction)
	}
}

func TestCountForChatWithoutEvents(t *testing.T) {
	chatID := newEventChat()
	deleteEventsFor(t, chatID)
	now := time.Now().UTC()

	total, topAction, err := CountForChat(chatID, now.Add(-7*24*time.Hour), now)
	if err != nil {
		t.Fatalf("CountForChat() error = %v", err)
	}
	if total != 0 || topAction != "" {
		t.Fatalf("CountForChat() = %d, %q, want 0 and no action", total, topAction)
	}
}

func TestDeleteExpiredBeforeRemovesOnlyOldEvents(t *testing.T) {
	oldChatID := newEventChat()
	freshChatID := newEventChat()
	deleteEventsFor(t, oldChatID)
	deleteEventsFor(t, freshChatID)
	now := time.Now().UTC()
	recordEvent(t, models.ModerationEvent{
		ChatId: oldChatID, ActorId: 1, TargetUserId: 42,
		Action: models.ModerationActionBan, CreatedAt: now.Add(-181 * 24 * time.Hour),
	})
	recordEvent(t, models.ModerationEvent{
		ChatId: freshChatID, ActorId: 1, TargetUserId: 42,
		Action: models.ModerationActionBan, CreatedAt: now.Add(-179 * 24 * time.Hour),
	})

	deleted, err := DeleteExpiredBefore(now.Add(-180 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("DeleteExpiredBefore() error = %v", err)
	}
	// Other packages may share a PostgreSQL test database, so only our own
	// rows are checked strictly; the old event must be among the deleted.
	if deleted < 1 {
		t.Fatalf("DeleteExpiredBefore() deleted = %d, want the old event removed", deleted)
	}
	if rows := eventsForChat(t, oldChatID); len(rows) != 0 {
		t.Fatalf("old chat still has %d events, want none", len(rows))
	}
	if rows := eventsForChat(t, freshChatID); len(rows) != 1 {
		t.Fatalf("fresh chat has %d events, want the one inside retention", len(rows))
	}
}

// newSignalFixture returns a target user and n chat ids no other test knows,
// removed when the test ends.
func newSignalFixture(t *testing.T, n int) (userID int64, chatIDs []int64) {
	t.Helper()
	userID = newEventChat()
	for range n {
		chatID := newEventChat()
		deleteEventsFor(t, chatID)
		chatIDs = append(chatIDs, chatID)
	}
	return userID, chatIDs
}

func seedSignalEvent(t *testing.T, chatID, userID int64, action string, at time.Time) {
	t.Helper()
	recordEvent(t, models.ModerationEvent{
		ChatId: chatID, ActorId: 1, TargetUserId: userID, Action: action, CreatedAt: at,
	})
}

// ReputationSignal counts the distinct chats that banned or kicked the user
// inside a 30-day window, and reports an unban that reversed one of them.
func TestReputationSignal(t *testing.T) {
	const day = 24 * time.Hour
	type event struct {
		chat   int  // index into the test's four chats
		other  bool // the event targets another user
		action string
		age    time.Duration
	}
	// inThreeChats is one action of the same age in each of the first three
	// chats, followed by extra.
	inThreeChats := func(action string, age time.Duration, extra ...event) []event {
		return append([]event{{0, false, action, age}, {1, false, action, age}, {2, false, action, age}}, extra...)
	}
	tests := []struct {
		name         string
		events       []event
		wantChats    int
		wantUnbanned bool
	}{
		{
			// Two bans in the first chat and a kick in the second count as two
			// chats, never as three removals. An old removal, another user's
			// removal and a mute are not part of it.
			name: "counts distinct chats",
			events: []event{
				{0, false, models.ModerationActionBan, 5 * day},
				{0, false, models.ModerationActionBan, 4 * day},
				{1, false, models.ModerationActionKick, 3 * day},
				{2, false, models.ModerationActionBan, 31 * day},
				{3, true, models.ModerationActionBan, time.Hour},
				{2, false, models.ModerationActionMute, time.Hour},
			},
			wantChats: 2,
		},
		{name: "ignores events before the window", events: inThreeChats(models.ModerationActionBan, 31*day)},
		// /unmute records nothing (C1), and the action CHECK rejects "unmute", so a
		// user's only event can be a mute; it must never count as a removal.
		{name: "ignores mute events", events: inThreeChats(models.ModerationActionMute, time.Hour)},
		{
			name:         "reports an unban inside the window",
			events:       inThreeChats(models.ModerationActionBan, 5*day, event{0, false, models.ModerationActionUnban, time.Hour}),
			wantChats:    3,
			wantUnbanned: true,
		},
		{
			// The fourth chat never banned or kicked the user, so its /unban is a no-op.
			name:      "ignores an unban in another chat",
			events:    inThreeChats(models.ModerationActionBan, 5*day, event{3, false, models.ModerationActionUnban, time.Hour}),
			wantChats: 3,
		},
		{
			// Same chat, but the unban came before the ban, so it reversed nothing.
			name:      "ignores an unban before the removal",
			events:    inThreeChats(models.ModerationActionBan, 5*day, event{0, false, models.ModerationActionUnban, 6 * day}),
			wantChats: 3,
		},
		{
			name:      "ignores an unban before the window",
			events:    inThreeChats(models.ModerationActionBan, 5*day, event{0, false, models.ModerationActionUnban, 31 * day}),
			wantChats: 3,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			userID, chats := newSignalFixture(t, 4)
			otherUserID := newEventChat()
			for _, ev := range tc.events {
				target := userID
				if ev.other {
					target = otherUserID
				}
				seedSignalEvent(t, chats[ev.chat], target, ev.action, now.Add(-ev.age))
			}

			gotChats, unbanned, err := ReputationSignal(userID, now.Add(-30*day))
			if err != nil {
				t.Fatalf("ReputationSignal() error = %v", err)
			}
			if gotChats != tc.wantChats || unbanned != tc.wantUnbanned {
				t.Fatalf("ReputationSignal() = %d, %v; want %d, %v", gotChats, unbanned, tc.wantChats, tc.wantUnbanned)
			}
		})
	}
}
