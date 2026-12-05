//go:build testtools

package disabling

import "slices"

// IsCommandDisabled reports whether cmd is in the chat's cached list of
// disabled commands.
func IsCommandDisabled(chatId int64, cmd string) bool {
	return slices.Contains(GetChatDisabledCMDsCached(chatId), cmd)
}
