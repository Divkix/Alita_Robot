---
title: Blacklists Commands
description: Complete guide to Blacklists module commands and features
---

# 📦 Blacklists Commands

*User Commands:*
× /blacklists: Check all the blacklists in chat.

*Admin Commands:*
× /addblacklist `<trigger>`: Blacklists the word in the current chat.
× /rmblacklist `<trigger>`: Removes the word from current Blacklisted Words in Chat.
× /blaction `<mute/kick/ban/warn/none/tban/tmute> [duration]`: Sets the action to be performed by bot when a blacklist word is detected. Temporary actions require a duration, such as `/blaction tban 1d` or `/blaction tmute 2h`. With no arguments, shows the current action and duration.
× /blacklistaction: Same as above

*Owner Only:*
× /remallbl /rmallbl /rmblocklistall /rmallblocklist: Removes all the blacklisted words from chat

*Note:*
The Default mode for Blacklist is **warn**, which will delete the message and issue a warning to the user.

**Available Actions:**
The following actions can be set using `/blaction`:
- `none` - Just deletes the message without any further action
- `warn` - Deletes message and issues a warning to the user (default)
- `mute` - Deletes message and mutes the user
- `kick` - Deletes message and kicks the user (they can rejoin)
- `ban` - Deletes message and permanently bans the user
- `tban` - Deletes message and bans the user for the required duration
- `tmute` - Deletes message and mutes the user for the required duration

Temporary durations range from **1 minute to 366 days**, using `m`, `h`, `d`, or `w`. The action and duration apply to every word, including words added later. Switching to an untimed action clears the duration. Older temporary-action settings without a usable duration keep the **one-hour** fallback; temporary actions do not punish channel senders.

**Commands:**
- `/addblacklist &lt;trigger&gt;` - Blacklists the word in the current chat
- `/rmblacklist &lt;trigger&gt;` - Removes the word from current Blacklisted Words in Chat
- `/blaction &lt;mute/kick/ban/warn/none/tban/tmute&gt; [duration]` - Sets the action to be performed by bot when a blacklist word is detected
- `/remallbl` / `/rmallbl` / `/rmblocklistall` / `/rmallblocklist` - Removes all the blacklisted words from chat (Owner Only)

<!-- generated:commands Blacklists (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/blacklists`, `/blocklists` | list blacklisted words | Everyone | Admin | ✅ | ✅ |
| `/addblacklist`, `/blacklist`, `/addblocklist`, `/blocklist` | blacklist a word | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/rmblacklist`, `/rmblocklist`, `/unblacklist` | remove a word from the blacklist | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/blaction`, `/blacklistaction` | action on a blacklisted word: mute, kick, ban, warn, none, or tban/tmute with a required duration (e.g. tban 1d) | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/remallbl`, `/rmallbl`, `/rmblocklistall`, `/rmallblocklist` | remove all blacklisted words | Group owner | — | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/blacklists "My Group"
/addblacklist @mygroup spamword
/rmblacklist @mygroup spamword
/blaction @mygroup tban 1d
/remallbl @mygroup
```

`/help` also finds this module as: `blacklist`, `unblacklist`, `blocklist`, `addblocklist`.

<!-- /generated:commands -->

## Usage Examples

### Basic Usage

```
/addblacklist spam
/blaction tban 1d
/blaction tmute 2h
/blaction
```

For detailed command usage, refer to the commands table above.
