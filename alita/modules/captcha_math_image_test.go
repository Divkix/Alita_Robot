//go:build testtools

package modules

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/i18n"
)

const mockMessageTypesYAML = `
message_type_text: "text"
message_type_sticker: "sticker"
message_type_document: "document"
message_type_photo: "photo"
message_type_audio: "audio"
message_type_voice: "voice"
message_type_video: "video"
message_type_video_note: "video note"
message_type_unknown: "unknown"
`

func TestIsPermanentUnmuteError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"unrelated error", errors.New("rate limit exceeded"), false},
		{"user not found", errors.New("user not found"), true},
		{"USER_NOT_PARTICIPANT", errors.New("USER_NOT_PARTICIPANT"), true},
		{"bot was kicked", errors.New("bot was kicked"), false},
		{"chat not found", errors.New("chat not found"), false},
		{"group chat was deactivated", errors.New("group chat was deactivated"), true},
		{"bot is not a member", errors.New("bot is not a member"), false},
		{"PEER_ID_INVALID", errors.New("PEER_ID_INVALID"), false},
		{"user is an administrator", errors.New("user is an administrator"), true},
		{"not enough rights", errors.New("not enough rights"), false},
		{"false positive", errors.New("user found and active"), false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := isPermanentUnmuteError(tc.err)
			if got != tc.want {
				t.Fatalf("isPermanentUnmuteError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestMessageTypeToString(t *testing.T) {
	tr, err := i18n.NewTestTranslator(mockMessageTypesYAML)
	if err != nil {
		t.Fatalf("NewTestTranslator() error = %v", err)
	}

	tests := []struct {
		msgType int
		want    string
	}{
		{db.TEXT, "text"},
		{db.STICKER, "sticker"},
		{db.DOCUMENT, "document"},
		{db.PHOTO, "photo"},
		{db.AUDIO, "audio"},
		{db.VOICE, "voice"},
		{db.VIDEO, "video"},
		{db.VIDEO_NOTE, "video note"},
		{999, "unknown"},
		{0, "unknown"},
	}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("type_%d", tc.msgType), func(t *testing.T) {
			got := messageTypeToString(tr, tc.msgType)
			if got != tc.want {
				t.Fatalf("messageTypeToString(%d) = %q, want %q", tc.msgType, got, tc.want)
			}
		})
	}
}

// The old decoys were answer + U[-10,+9], so the true answer sat near the
// middle of the four numbers and guessing the option closest to their mean
// won over half the time. Decoys drawn from the answer's own distribution
// leave that guess at chance; 0.32 over 2000 samples is far above the ~0.25
// expected and far below the old leak.
func TestGenerateMathCaptchaDecoysDoNotLeakTheAnswer(t *testing.T) {
	const samples = 2000
	meanRankHits := 0
	for range samples {
		_, answer, options, err := generateMathCaptcha()
		if err != nil {
			t.Fatalf("generateMathCaptcha() error = %v", err)
		}
		if len(options) != 4 {
			t.Fatalf("options = %v, want 4", options)
		}
		answerValue, err := strconv.Atoi(answer)
		if err != nil {
			t.Fatalf("answer %q is not an integer: %v", answer, err)
		}

		values := make([]int, len(options))
		seen := make(map[int]struct{}, len(options))
		answerPresent := false
		for j, option := range options {
			value, err := strconv.Atoi(option)
			if err != nil || value <= 0 {
				t.Fatalf("option %q is not a positive integer", option)
			}
			if _, duplicate := seen[value]; duplicate {
				t.Fatalf("duplicate option %d in %v", value, options)
			}
			seen[value] = struct{}{}
			values[j] = value
			if value == answerValue {
				answerPresent = true
			}
		}
		if !answerPresent {
			t.Fatalf("answer %d missing from options %v", answerValue, options)
		}

		mean := 0.0
		for _, value := range values {
			mean += float64(value)
		}
		mean /= float64(len(values))
		closest := values[0]
		for _, value := range values[1:] {
			if math.Abs(float64(value)-mean) < math.Abs(float64(closest)-mean) {
				closest = value
			}
		}
		if closest == answerValue {
			meanRankHits++
		}
	}
	if rate := float64(meanRankHits) / samples; rate > 0.32 {
		t.Fatalf("answer was the option closest to the mean %d/%d times (%.3f), want <= 0.32", meanRankHits, samples, rate)
	}
}

func TestBuildCaptchaKeyboardFailsClosed(t *testing.T) {
	keyboard, ok := buildCaptchaKeyboard(7, 0, "7", []string{"7", "8", "9", "10"}, false, "")
	if !ok {
		t.Fatal("buildCaptchaKeyboard(valid) ok = false")
	}
	if len(keyboard.InlineKeyboard) != 4 {
		t.Fatalf("verify rows = %d, want 4", len(keyboard.InlineKeyboard))
	}
	decoded, ok := decodeCallbackData(keyboard.InlineKeyboard[0][0].CallbackData, "captcha_verify")
	if !ok {
		t.Fatal("verify callback data does not decode")
	}
	if _, present := decoded.Field("u"); present {
		t.Fatal("verify callback data still carries a user id")
	}

	if _, ok := buildCaptchaKeyboard(7, 0, "7", []string{"8", "9", "10", "11"}, false, ""); ok {
		t.Fatal("buildCaptchaKeyboard(missing answer) ok = true, want fail-closed")
	}
	if _, ok := buildCaptchaKeyboard(7, 0, "7", []string{"7", strings.Repeat("x", 64)}, false, ""); ok {
		t.Fatal("buildCaptchaKeyboard(unencodable option) ok = true, want fail-closed")
	}
}

func TestGenerateTextCaptcha(t *testing.T) {
	answer, imageBytes, options, err := generateTextCaptcha()
	if err != nil {
		t.Fatalf("generateTextCaptcha() error = %v", err)
	}
	assertCaptchaChallenge(t, answer, imageBytes, options, false)
}

func TestGenerateMathImageCaptcha(t *testing.T) {
	answer, imageBytes, options, err := generateMathImageCaptcha()
	if err != nil {
		t.Fatalf("generateMathImageCaptcha() error = %v", err)
	}
	assertCaptchaChallenge(t, answer, imageBytes, options, true)
}

func assertCaptchaChallenge(t *testing.T, answer string, imageBytes []byte, options []string, numeric bool) {
	t.Helper()

	if answer == "" {
		t.Fatal("expected non-empty answer")
	}
	if len(imageBytes) == 0 {
		t.Fatal("expected non-empty image bytes")
	}
	if len(imageBytes) < 8 || string(imageBytes[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("expected PNG image bytes, got prefix %q", string(imageBytes[:min(len(imageBytes), 8)]))
	}
	if len(options) != 4 {
		t.Fatalf("expected exactly 4 answer options, got %d: %v", len(options), options)
	}
	if !slices.Contains(options, answer) {
		t.Fatalf("answer %q not present in options %v", answer, options)
	}

	seen := make(map[string]struct{}, len(options))
	for _, option := range options {
		if option == "" {
			t.Fatalf("empty option in %v", options)
		}
		if _, ok := seen[option]; ok {
			t.Fatalf("duplicate option %q in %v", option, options)
		}
		seen[option] = struct{}{}
		if numeric {
			if _, err := strconv.Atoi(option); err != nil {
				t.Fatalf("numeric captcha option %q is not an integer: %v", option, err)
			}
		}
	}
}

func TestFormatMathQuestionUsesASCIIForMultiplication(t *testing.T) {
	got := formatMathQuestion(10, 3, "*")
	want := "10 x 3"
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}
