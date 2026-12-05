//go:build testtools

package modules

import (
	"strings"
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"

	db_filters "github.com/divkix/Alita_Robot/alita/db/filters"
	"github.com/divkix/Alita_Robot/alita/db/greetings"
	"github.com/divkix/Alita_Robot/alita/db/notes"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
)

// Commands that save content take it from the typed text or the replied-to
// message. In a forum topic Telegram attaches the topic's creation message as
// the reply; it is not a content source.

func TestSaveContentInTopic(t *testing.T) {
	for _, tt := range []struct {
		command, typed, needText string
		run                      func(*gotgbot.Bot, *ext.Context) error
		// stored is the saved content and whether any is saved.
		stored func(t *testing.T, chatID int64) (string, bool)
	}{
		{
			command: "/save rules", typed: "Be kind", needText: "notes_invalid", run: notesModule.addNote,
			stored: func(_ *testing.T, id int64) (string, bool) {
				if note := notes.GetNote(id, "rules"); note != nil {
					return note.NoteContent, true
				}
				return "", false
			},
		},
		{
			command: "/filter hello", typed: "Hi there", needText: "filters_invalid", run: filtersModule.addFilter,
			stored: func(t *testing.T, id int64) (string, bool) {
				stored, err := db_filters.GetChatFiltersCached(id)
				if err != nil {
					t.Fatalf("GetChatFiltersCached() error = %v", err)
				}
				for _, filter := range stored {
					if filter.KeyWord == "hello" {
						return filter.FilterReply, true
					}
				}
				return "", false
			},
		},
		{
			command: "/setwelcome", typed: "Hello {first}", needText: "content_need_welcome_content", run: greetingsModule.setWelcome,
			stored: func(_ *testing.T, id int64) (string, bool) {
				return greetings.GetGreetingSettings(id).WelcomeSettings.WelcomeText, true
			},
		},
		{
			command: "/setgoodbye", typed: "Hello {first}", needText: "content_need_goodbye_content", run: greetingsModule.setGoodbye,
			stored: func(_ *testing.T, id int64) (string, bool) {
				return greetings.GetGreetingSettings(id).GoodbyeSettings.GoodbyeText, true
			},
		},
	} {
		t.Run(tt.command+" takes typed text", func(t *testing.T) {
			useRealLocales(t)
			f := newAdminChatFixture(t)
			f.chat.IsForum = true
			ctx := sentInTopic(newModuleMessageContext(f.bot, f.chat, f.admin, tt.command+" "+tt.typed), nil)
			if err := tt.run(f.bot, ctx); err != ext.EndGroups {
				t.Fatalf("%s error = %v, want EndGroups", tt.command, err)
			}
			if got, ok := tt.stored(t, f.chat.Id); !ok || got != tt.typed {
				t.Fatalf("stored = %q (saved %t), want the typed text", got, ok)
			}
		})
		t.Run(tt.command+" without content asks for it", func(t *testing.T) {
			useRealLocales(t)
			f := newAdminChatFixture(t)
			f.chat.IsForum = true
			before, saved := tt.stored(t, f.chat.Id)
			ctx := sentInTopic(newModuleMessageContext(f.bot, f.chat, f.admin, tt.command), nil)
			if err := tt.run(f.bot, ctx); err != ext.EndGroups {
				t.Fatalf("%s error = %v, want EndGroups", tt.command, err)
			}
			if got, ok := tt.stored(t, f.chat.Id); got != before || ok != saved {
				t.Fatalf("stored = %q (saved %t), want it unchanged (%q, saved %t)", got, ok, before, saved)
			}
			if got, want := lastMessageTo(t, f.client, f.chat.Id), translated(t, tt.needText); got != want {
				t.Fatalf("reply = %q, want %q", got, want)
			}
		})
	}
}

func TestSaveNoteFromOrdinaryReplyInTopic(t *testing.T) {
	useRealLocales(t)
	f := newAdminChatFixture(t)
	f.chat.IsForum = true

	ctx := sentInTopic(newModuleMessageContext(f.bot, f.chat, f.admin, "/save rules"), &gotgbot.Message{
		MessageId: 50, Date: 1, Chat: f.chat, From: &f.member, MessageThreadId: forumTopicID, IsTopicMessage: true,
		Text: "No spam please",
	})
	if err := notesModule.addNote(f.bot, ctx); err != ext.EndGroups {
		t.Fatalf("addNote() error = %v, want EndGroups", err)
	}
	if note := notes.GetNote(f.chat.Id, "rules"); note == nil || !strings.Contains(note.NoteContent, "No spam please") {
		t.Fatalf("note = %+v, want the replied message's text", note)
	}
}

func permaPinInTopic(t *testing.T, f adminChatFixture, text string) {
	t.Helper()
	f.chat.IsForum = true
	cmdCtx, err := helpers.BuildCommandContext(f.bot, sentInTopic(newModuleMessageContext(f.bot, f.chat, f.admin, text), nil))
	if err != nil {
		t.Fatalf("BuildCommandContext failed: %v", err)
	}
	if err := pinsModule.permaPin(cmdCtx); err != ext.EndGroups {
		t.Fatalf("permaPin() error = %v, want EndGroups", err)
	}
}

func TestPermaPinInTopicPinsTypedText(t *testing.T) {
	useRealLocales(t)
	f := newAdminChatFixture(t)
	permaPinInTopic(t, f, "/permapin keep pinned")

	sent := f.client.callsFor("sendMessage")
	if len(sent) == 0 || sent[0].Params["text"] != "keep pinned" {
		t.Fatalf("sendMessage calls = %+v, want the typed text sent first", sent)
	}
	assertParams(t, f.client.onlyCall(t, "pinChatMessage"), map[string]any{"chat_id": f.chat.Id, "message_id": 9001})
}

func TestPermaPinInTopicWithoutContentAsksForIt(t *testing.T) {
	useRealLocales(t)
	f := newAdminChatFixture(t)
	permaPinInTopic(t, f, "/permapin")

	if calls := f.client.callsFor("pinChatMessage"); len(calls) != 0 {
		t.Fatalf("pinChatMessage calls = %d, want none", len(calls))
	}
	if got, want := lastMessageTo(t, f.client, f.chat.Id), translated(t, "pins_permapin_reply_or_text"); got != want {
		t.Fatalf("reply = %q, want %q", got, want)
	}
}

// /tr in a topic without a deliberate reply reads its own arguments; these
// cases stop before any network request.
func TestTranslateInTopicIgnoresTheImplicitReply(t *testing.T) {
	for _, tt := range []struct{ text, wantKey string }{
		{"/tr", "misc_need_text_and_lang"},
		{"/tr es", "misc_provide_text_translate"},
	} {
		t.Run(tt.text, func(t *testing.T) {
			useRealLocales(t)
			f := newAdminChatFixture(t)
			f.chat.IsForum = true
			ctx := sentInTopic(newModuleMessageContext(f.bot, f.chat, f.admin, tt.text), nil)
			if err := miscModule.translate(f.bot, ctx); err != ext.EndGroups {
				t.Fatalf("translate() error = %v, want EndGroups", err)
			}
			if got, want := lastMessageTo(t, f.client, f.chat.Id), translated(t, tt.wantKey); got != want {
				t.Fatalf("reply = %q, want %q", got, want)
			}
		})
	}
}
