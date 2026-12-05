//go:build testtools

package content

import (
	"os"
	"strings"
	"testing"

	tgmd2html "github.com/PaulSonOfLars/gotg_md2html"
	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/i18n"
)

// useEnglishLocale loads the real en.yml into the i18n manager, which this
// package's tests otherwise run without. It swaps a global, so callers must not
// call t.Parallel.
func useEnglishLocale(t *testing.T) {
	t.Helper()

	raw, err := os.ReadFile("../../../locales/en.yml")
	if err != nil {
		t.Fatalf("read en.yml: %v", err)
	}
	restore, err := i18n.OverrideManagerForTest(string(raw))
	if err != nil {
		t.Fatalf("OverrideManagerForTest: %v", err)
	}
	t.Cleanup(restore)
}

func TestExtractNoteAndFilterNilMessage(t *testing.T) {
	t.Parallel()

	result := ExtractNoteAndFilter(nil, false, "en")
	if result.DataType != -1 {
		t.Fatalf("expected dataType=-1 for nil message, got %d", result.DataType)
	}
	if result.ErrorMsg == "" {
		t.Fatalf("expected errorMsg for nil message")
	}
}

func TestExtractNoteAndFilterDirectText(t *testing.T) {
	t.Parallel()

	msg := &gotgbot.Message{
		Text: "/save keyword hello world",
	}
	result := ExtractNoteAndFilter(msg, false, "en")
	if result.DataType != db.TEXT {
		t.Fatalf("expected dataType=%d for text message, got %d", db.TEXT, result.DataType)
	}
	if result.KeyWord != "keyword" {
		t.Fatalf("expected keyword %q, got %q", "keyword", result.KeyWord)
	}
	if result.Text != "hello world" {
		t.Fatalf("expected text %q, got %q", "hello world", result.Text)
	}
}

func TestExtractNoteAndFilterOptions(t *testing.T) {
	t.Parallel()

	msg := &gotgbot.Message{
		Text: "/save keyword hello {private} {admin} {preview}",
	}
	if filter := ExtractNoteAndFilter(msg, true, "en"); filter.PvtOnly || filter.AdminOnly || filter.WebPreview {
		t.Fatalf("filter options = %+v, want none: filters take no note options", filter)
	}
	result := ExtractNoteAndFilter(msg, false, "en")
	if result.DataType != db.TEXT {
		t.Fatalf("expected dataType=%d, got %d", db.TEXT, result.DataType)
	}
	if !result.PvtOnly {
		t.Fatal("expected PvtOnly=true")
	}
	if !result.AdminOnly {
		t.Fatal("expected AdminOnly=true")
	}
	if !result.WebPreview {
		t.Fatal("expected WebPreview=true")
	}
	if !strings.Contains(result.Text, "{private}") {
		t.Fatal("expected {private} to be preserved in text")
	}
}

// Help tells users to quote a trigger of several words, as /stop expects. A
// quoted trigger is the filter's name; an unterminated or empty quote, or a
// quote with nothing after it, leaves the filter without content.
func TestExtractNoteAndFilterFilterTriggers(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name         string
		text         string
		reply        *gotgbot.Message
		wantKeyWord  string
		wantText     string
		wantDataType int
	}{
		{name: "quoted trigger", text: `/filter "hello friend" Hello back`, wantKeyWord: "hello friend", wantText: "Hello back", wantDataType: db.TEXT},
		{name: "unquoted trigger", text: "/filter hello Hello there", wantKeyWord: "hello", wantText: "Hello there", wantDataType: db.TEXT},
		{name: "non-latin trigger", text: "/filter привет текст", wantKeyWord: "привет", wantText: "текст", wantDataType: db.TEXT},
		{name: "quoted trigger without content", text: `/filter "hello friend" `, wantKeyWord: "hello friend", wantDataType: -1},
		{name: "quoted trigger without body", text: `/filter "hello friend"`, wantDataType: -1},
		{name: "unterminated quote", text: `/filter "unterminated hi`, wantDataType: -1},
		{name: "empty quote", text: `/filter "" hi`, wantDataType: -1},
		{name: "quoted trigger on a reply", text: `/filter "hello friend"`, reply: &gotgbot.Message{Text: "Hi there"}, wantKeyWord: "hello friend", wantText: "Hi there", wantDataType: db.TEXT},
		{name: "unquoted words on a reply", text: "/filter hello friend", reply: &gotgbot.Message{Text: "Hi there"}, wantKeyWord: "hello friend", wantText: "Hi there", wantDataType: db.TEXT},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			result := ExtractNoteAndFilter(&gotgbot.Message{Text: tt.text, ReplyToMessage: tt.reply}, true, "en")
			if result.DataType != tt.wantDataType {
				t.Fatalf("DataType = %d, want %d", result.DataType, tt.wantDataType)
			}
			if tt.wantKeyWord != "" && result.KeyWord != tt.wantKeyWord {
				t.Errorf("KeyWord = %q, want %q", result.KeyWord, tt.wantKeyWord)
			}
			if tt.wantDataType != -1 && result.Text != tt.wantText {
				t.Errorf("Text = %q, want %q", result.Text, tt.wantText)
			}
		})
	}
}

// Replying with a name of several words saves the replied message, not the
// trailing name words.
func TestExtractNoteAndFilterReplyKeepsTheRepliedContent(t *testing.T) {
	t.Parallel()

	t.Run("note on an uncaptioned media reply", func(t *testing.T) {
		t.Parallel()
		result := ExtractNoteAndFilter(&gotgbot.Message{
			Text:           "/save a b",
			ReplyToMessage: &gotgbot.Message{Video: &gotgbot.Video{FileId: "video_ab"}},
		}, false, "en")
		if result.DataType != db.VIDEO || result.FileID != "video_ab" || result.Text != "" {
			t.Fatalf("result = {FileID:%q Text:%q DataType:%d}, want video_ab / empty / VIDEO", result.FileID, result.Text, result.DataType)
		}
	})
}

// On a reply a note is named by its first word, which #name and /get look up,
// while a filter keeps every word as its trigger phrase.
func TestExtractNoteAndFilterReplyKeyword(t *testing.T) {
	t.Parallel()

	note := ExtractNoteAndFilter(&gotgbot.Message{
		Text:           "/save foo bar",
		ReplyToMessage: &gotgbot.Message{Text: "hello"},
	}, false, "en")
	if note.KeyWord != "foo" {
		t.Fatalf("note KeyWord = %q, want foo", note.KeyWord)
	}
}

// A filter or note typed directly keeps its line breaks and formatting.
func TestExtractNoteAndFilterDirectBodyKeepsFormatting(t *testing.T) {
	t.Parallel()

	t.Run("line breaks", func(t *testing.T) {
		t.Parallel()
		result := ExtractNoteAndFilter(&gotgbot.Message{Text: "/filter hello Line one\nLine two"}, true, "en")
		if result.DataType != db.TEXT || result.KeyWord != "hello" || result.Text != "Line one\nLine two" {
			t.Fatalf("result = {KeyWord:%q Text:%q DataType:%d}", result.KeyWord, result.Text, result.DataType)
		}
	})

	t.Run("bold entity", func(t *testing.T) {
		t.Parallel()
		text := "/filter hello Line one\nLine two"
		result := ExtractNoteAndFilter(&gotgbot.Message{
			Text:     text,
			Entities: []gotgbot.MessageEntity{{Type: "bold", Offset: int64(strings.Index(text, "two")), Length: 3}},
		}, true, "en")
		if result.DataType != db.TEXT || !strings.Contains(result.Text, "<b>two</b>") {
			t.Fatalf("result = {Text:%q DataType:%d}, want bold kept", result.Text, result.DataType)
		}
	})

	t.Run("note name followed by a newline", func(t *testing.T) {
		t.Parallel()
		result := ExtractNoteAndFilter(&gotgbot.Message{Text: "/save kw\nbody"}, false, "en")
		if result.DataType != db.TEXT || result.KeyWord != "kw" || result.Text != "body" {
			t.Fatalf("result = {KeyWord:%q Text:%q DataType:%d}", result.KeyWord, result.Text, result.DataType)
		}
	})

	t.Run("command followed by a newline", func(t *testing.T) {
		t.Parallel()
		var rawText string
		msg := &gotgbot.Message{Text: "/filter\nhello body"}
		setRawText(msg, commandArgs(msg.Text), &rawText)
		if rawText != "hello body" {
			t.Fatalf("rawText = %q, want %q", rawText, "hello body")
		}
	})
}

func TestExtractWelcomeDirectText(t *testing.T) {
	t.Parallel()

	msg := &gotgbot.Message{
		Text: "/setwelcome hello {first}",
	}
	result := ExtractWelcome(msg, "welcome", "en")
	if result.DataType != db.TEXT {
		t.Fatalf("expected dataType=%d, got %d", db.TEXT, result.DataType)
	}
	if result.Text != "hello {first}" {
		t.Fatalf("expected text %q, got %q", "hello {first}", result.Text)
	}
}

func TestExtractWelcomeReplyMedia(t *testing.T) {
	t.Parallel()

	msg := &gotgbot.Message{
		Text: "/setwelcome",
		ReplyToMessage: &gotgbot.Message{
			Photo: []gotgbot.PhotoSize{
				{FileId: "small", Width: 100, Height: 100},
				{FileId: "large", Width: 800, Height: 600},
			},
		},
	}
	result := ExtractWelcome(msg, "welcome", "en")
	if result.DataType != db.PHOTO {
		t.Fatalf("expected dataType=%d for photo reply, got %d", db.PHOTO, result.DataType)
	}
	if result.FileID != "large" {
		t.Fatalf("expected fileID %q, got %q", "large", result.FileID)
	}
}

// The command handler matches a command sent as a media caption, so Text is
// empty; extraction must answer with the no-content error, not panic.
func TestExtractCaptionCommandWithoutText(t *testing.T) {
	t.Parallel()

	photo := []gotgbot.PhotoSize{{FileId: "p", Width: 100, Height: 100}}
	for _, caption := range []string{"/setwelcome", "/setwelcome hello"} {
		msg := &gotgbot.Message{Caption: caption, Photo: photo}
		if got := ExtractWelcome(msg, "welcome", "en"); got.DataType != -1 || got.ErrorMsg == "" {
			t.Errorf("ExtractWelcome(caption %q) = {DataType:%d ErrorMsg:%q}, want no-content error", caption, got.DataType, got.ErrorMsg)
		}
		if got := ExtractNoteAndFilter(msg, false, "en"); got.DataType != -1 || got.ErrorMsg == "" {
			t.Errorf("ExtractNoteAndFilter(caption %q) = {DataType:%d ErrorMsg:%q}, want no-content error", caption, got.DataType, got.ErrorMsg)
		}
	}
}

// The empty /setwelcome and /setgoodbye replies are whole translated
// sentences, so the English command word never lands in another locale.
func TestExtractWelcomeNoContentNamesTheGreeting(t *testing.T) {
	useEnglishLocale(t)

	tr := i18n.MustNewTranslator("en")
	for greetingType, key := range map[string]string{
		"welcome": "content_need_welcome_content",
		"goodbye": "content_need_goodbye_content",
	} {
		want, _ := tr.GetString(key)
		if want == "" {
			t.Fatalf("en locale has no %s", key)
		}
		result := ExtractWelcome(&gotgbot.Message{Text: "/set" + greetingType}, greetingType, "en")
		if result.ErrorMsg != want {
			t.Errorf("ExtractWelcome(%s) error = %q, want %q", greetingType, result.ErrorMsg, want)
		}
	}
}

func TestExtractMediaFromReply(t *testing.T) {
	tests := []struct {
		name     string
		msg      *gotgbot.Message
		wantFile string
		wantType int
	}{
		{
			name: "photo",
			msg: &gotgbot.Message{
				Photo: []gotgbot.PhotoSize{
					{FileId: "small", Width: 100, Height: 100},
					{FileId: "large_photo", Width: 800, Height: 600},
				},
			},
			wantFile: "large_photo",
			wantType: db.PHOTO,
		},
		{
			name:     "video",
			msg:      &gotgbot.Message{Video: &gotgbot.Video{FileId: "video_123"}},
			wantFile: "video_123",
			wantType: db.VIDEO,
		},
		{
			name:     "audio",
			msg:      &gotgbot.Message{Audio: &gotgbot.Audio{FileId: "audio_456"}},
			wantFile: "audio_456",
			wantType: db.AUDIO,
		},
		{
			name:     "voice",
			msg:      &gotgbot.Message{Voice: &gotgbot.Voice{FileId: "voice_789"}},
			wantFile: "voice_789",
			wantType: db.VOICE,
		},
		{
			name:     "video note",
			msg:      &gotgbot.Message{VideoNote: &gotgbot.VideoNote{FileId: "vn_abc"}},
			wantFile: "vn_abc",
			wantType: db.VIDEO_NOTE,
		},
		{
			name:     "document",
			msg:      &gotgbot.Message{Document: &gotgbot.Document{FileId: "doc_def"}},
			wantFile: "doc_def",
			wantType: db.DOCUMENT,
		},
		{
			name:     "sticker",
			msg:      &gotgbot.Message{Sticker: &gotgbot.Sticker{FileId: "sticker_ghi"}},
			wantFile: "sticker_ghi",
			wantType: db.STICKER,
		},
		{
			name:     "animation",
			msg:      &gotgbot.Message{Animation: &gotgbot.Animation{FileId: "anim_xyz"}},
			wantFile: "anim_xyz",
			wantType: db.DOCUMENT,
		},
		{
			name:     "text only",
			msg:      &gotgbot.Message{Text: "Hello world"},
			wantFile: "",
			wantType: -1,
		},
		{
			name:     "nil message",
			msg:      nil,
			wantFile: "",
			wantType: -1,
		},
		{
			name: "sticker priority over document",
			msg: &gotgbot.Message{
				Sticker:  &gotgbot.Sticker{FileId: "sticker_prio"},
				Document: &gotgbot.Document{FileId: "doc_other"},
			},
			wantFile: "sticker_prio",
			wantType: db.STICKER,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fileID, dt := extractMediaFromReply(tc.msg)
			if fileID != tc.wantFile {
				t.Fatalf("expected file_id %q, got %q", tc.wantFile, fileID)
			}
			if dt != tc.wantType {
				t.Fatalf("expected dataType=%d, got %d", tc.wantType, dt)
			}
		})
	}
}

func TestSetRawText(t *testing.T) {
	tests := []struct {
		name string
		msg  *gotgbot.Message
		want string
	}{
		{
			name: "direct text",
			msg:  &gotgbot.Message{Text: "/note hello world"},
			want: "hello world",
		},
		{
			name: "command only",
			msg:  &gotgbot.Message{Text: "/note"},
			want: "",
		},
		{
			name: "reply text",
			msg: &gotgbot.Message{
				Text: "/note mykeyword",
				ReplyToMessage: &gotgbot.Message{
					Text: "reply text content",
				},
			},
			want: "reply text content",
		},
		{
			name: "reply with args",
			msg: &gotgbot.Message{
				Text: "/note arg1 extra content here",
				ReplyToMessage: &gotgbot.Message{
					Text: "reply text",
				},
			},
			want: "extra content here",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var rawText string
			setRawText(tc.msg, commandArgs(tc.msg.Text), &rawText)
			if rawText != tc.want {
				t.Fatalf("expected %q, got %q", tc.want, rawText)
			}
		})
	}
}

func TestPreFixesRejectsOversizedOrBlankContent(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		text     string
		dataType int
		fileID   string
		wantType int
	}{
		{"text over 4096", strings.Repeat("a", 4097), db.TEXT, "", -1},
		{"caption over 1024", strings.Repeat("a", 1025), db.PHOTO, "file123", -1},
		{"blank text", "   \n\t\r ", db.TEXT, "", -1},
		{"blank caption on media", "   \n\t\r ", db.PHOTO, "file123", db.PHOTO},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			text, dataType, errorMsg := tc.text, tc.dataType, "initial"
			var dbButtons []db.Button
			preFixes(nil, "btn", &text, &dataType, tc.fileID, &dbButtons, &errorMsg, "en")
			if dataType != tc.wantType {
				t.Fatalf("dataType = %d, want %d", dataType, tc.wantType)
			}
			if len(tc.text) > 1024 && errorMsg == "initial" {
				t.Fatal("errorMsg not set for oversized content")
			}
		})
	}
}

func TestPreFixesValid(t *testing.T) {
	t.Parallel()

	text := "hello world"
	dataType := db.TEXT
	buttons := []tgmd2html.ButtonV2{
		{Name: "", Content: "https://example.com", SameLine: false},
		{Name: "Named", Content: "not-a-url", SameLine: false},
	}
	var dbButtons []db.Button
	errorMsg := "initial"

	preFixes(buttons, "Default", &text, &dataType, "", &dbButtons, &errorMsg, "en")

	if dataType != db.TEXT {
		t.Fatalf("expected dataType=%d, got %d", db.TEXT, dataType)
	}
	if len(dbButtons) != 1 {
		t.Fatalf("expected 1 valid button, got %d", len(dbButtons))
	}
	if dbButtons[0].Name != "Default" {
		t.Fatalf("expected default name %q, got %q", "Default", dbButtons[0].Name)
	}
	if dbButtons[0].Url != "https://example.com" {
		t.Fatalf("expected URL %q, got %q", "https://example.com", dbButtons[0].Url)
	}
	if text != "hello world" {
		t.Fatalf("expected text unchanged, got %q", text)
	}
}

func TestNotesParser(t *testing.T) {
	t.Parallel()

	sent := "Hello {private} {admin} {preview} {noprivate} {protect} {nonotif}"
	pvt, grp, admin, preview, protect, noNotif, clean := NotesParser(sent)

	if !pvt {
		t.Fatal("expected pvt=true")
	}
	if !grp {
		t.Fatal("expected grp=true")
	}
	if !admin {
		t.Fatal("expected admin=true")
	}
	if !preview {
		t.Fatal("expected preview=true")
	}
	if !protect {
		t.Fatal("expected protect=true")
	}
	if !noNotif {
		t.Fatal("expected noNotif=true")
	}
	if clean != "Hello      " {
		t.Fatalf("expected clean text %q, got %q", "Hello      ", clean)
	}
}

func TestNotesParserNone(t *testing.T) {
	t.Parallel()

	sent := "Hello world"
	pvt, grp, admin, preview, protect, noNotif, clean := NotesParser(sent)

	if pvt || grp || admin || preview || protect || noNotif {
		t.Fatal("expected all flags false")
	}
	if clean != "Hello world" {
		t.Fatalf("expected clean text unchanged, got %q", clean)
	}
}

func TestRevertButtons(t *testing.T) {
	t.Parallel()

	buttons := []db.Button{
		{Name: "Btn1", Url: "https://example.com", SameLine: false},
		{Name: "Btn2", Url: "https://test.com", SameLine: true},
	}

	result := RevertButtons(buttons)
	expected := "\n[Btn1](buttonurl://https://example.com)\n[Btn2](buttonurl://https://test.com:same)"
	if result != expected {
		t.Fatalf("expected %q, got %q", expected, result)
	}
}

func TestInlineKeyboardToButtonV2(t *testing.T) {
	t.Parallel()

	replyMarkup := &gotgbot.InlineKeyboardMarkup{
		InlineKeyboard: [][]gotgbot.InlineKeyboardButton{
			{
				{Text: "Google", Url: "https://google.com"},
				{Text: "Callback", CallbackData: "cb"},
			},
			{
				{Text: "Single", Url: "https://single.com"},
			},
		},
	}

	buttons := inlineKeyboardToButtonV2(replyMarkup)
	if len(buttons) != 2 {
		t.Fatalf("expected 2 buttons (callback filtered), got %d", len(buttons))
	}
	if buttons[0].Name != "Google" || buttons[0].SameLine != false {
		t.Fatal("first button mismatch")
	}
	if buttons[1].Name != "Single" || buttons[1].SameLine != false {
		t.Fatal("second button mismatch")
	}
}
