package modules

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	"github.com/stretchr/testify/require"

	"github.com/divkix/Alita_Robot/alita/db/chats"
)

func TestIsDeletedAccount(t *testing.T) {
	if !isDeletedAccount("") || !isDeletedAccount("Deleted Account") {
		t.Fatal("expected deleted-account detection")
	}
	if isDeletedAccount("Alice") {
		t.Fatal("live accounts must not be treated as deleted")
	}
}

// A long definition is cut on a character boundary, so Telegram accepts it.
func TestUDCutsLongDefinitionOnACharacterBoundary(t *testing.T) {
	def := strings.Repeat("a", 699) + strings.Repeat("é", 10)
	withMiscHTTPClient(t, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(`{"list":[{"word":"bot","definition":"` + def + `"}]}`)),
			Header:     make(http.Header),
		}, nil
	})})

	text, err := lookupUrbanDictionary("bot")
	require.NoError(t, err)
	require.True(t, utf8.ValidString(text), "definition is not valid UTF-8: %q", text[len(text)-8:])
	require.True(t, strings.HasSuffix(text, "…"), "definition does not end with the ellipsis")
}

func TestZombiesKicksDeletedAccounts(t *testing.T) {
	client := newModuleBotClient()
	client.responses["getChatMember"] = []byte(
		`{"status":"member","user":{"id":88,"is_bot":false,"first_name":"Deleted Account"}}`,
	)
	bot := newModuleTestBot(client)
	chatID := uniqueModuleChatID()
	require.NoError(t, chats.EnsureChatInDb(chatID, "zombie chat"))
	require.NoError(t, chats.AddChatMember(chatID, 88))

	chat := gotgbot.Chat{Id: chatID, Type: "supergroup", Title: "Zombie Chat"}
	admin := gotgbot.User{Id: 777000, FirstName: "Telegram"}
	if err := miscModule.zombies(bot, newModuleMessageContext(bot, chat, admin, "/zombies")); err != ext.EndGroups {
		t.Fatalf("zombies deleted: %v", err)
	}
	if calls := client.callsFor("unbanChatMember"); len(calls) == 0 {
		t.Fatal("expected deleted account to be kicked")
	}
}

func TestFetchJSONUnexpectedStatus(t *testing.T) {
	withMiscHTTPClient(t, &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 404,
			Body:       io.NopCloser(strings.NewReader("missing")),
			Header:     make(http.Header),
		}, nil
	})})
	var dest map[string]any
	if err := fetchJSON("https://example.invalid/x", &dest); err == nil {
		t.Fatal("expected status error")
	}
}
