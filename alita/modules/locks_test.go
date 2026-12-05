package modules

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

// The rtl lock blocks RTL text wherever a message carries it, captions included.
func TestRTLLockMatchesTextAndCaptions(t *testing.T) {
	t.Parallel()

	photo := []gotgbot.PhotoSize{{FileId: "photo-1"}}
	for _, tt := range []struct {
		name string
		msg  gotgbot.Message
		want bool
	}{
		{name: "rtl text", msg: gotgbot.Message{Text: "مرحبا"}, want: true},
		{name: "photo with rtl caption", msg: gotgbot.Message{Photo: photo, Caption: "مرحبا"}, want: true},
		{name: "photo with latin caption", msg: gotgbot.Message{Photo: photo, Caption: "hello"}, want: false},
		{name: "latin text", msg: gotgbot.Message{Text: "hello"}, want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := lockMap["rtl"](&tt.msg); got != tt.want {
				t.Fatalf("rtl lock match = %v, want %v", got, tt.want)
			}
		})
	}
}
