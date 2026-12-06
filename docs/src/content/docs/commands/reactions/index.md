---
title: Reactions Commands
description: Complete guide to Reactions module commands and features
---

# 📦 Reactions Commands

**🎭 Auto-Reactions**

Automatically react to messages with specific keywords!

Setup automated emoji reactions that trigger when users send specific words.

**User Commands:**
- /reactions - List configured reactions

**Admin Commands:**
- /addreaction <keyword> <emoji> - Add an auto-reaction
- /removereaction <keyword> - Remove a reaction
- /resetreactions - Clear all reactions

**Example:**
- /addreaction hello 👍 - Bot reacts with 👍 when someone says "hello"
- Only Telegram's standard reaction emoji (for example 👍 ❤ 🔥 🎉) can be used.

<!-- generated:commands Reactions (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/addreaction` | react to a keyword with an emoji | Admins with Change Group Info | — | ✅ | ❌ |
| `/removereaction` | remove a keyword reaction | Admins with Change Group Info | — | ✅ | ❌ |
| `/reactions` | list reactions | Everyone | — | ✅ | ❌ |
| `/resetreactions` | remove all reactions | Admins with Change Group Info | — | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/addreaction @mygroup hello 👍
/removereaction @mygroup hello
/reactions "My Group"
/resetreactions "My Group"
```

`/help` also finds this module as: `reaction`, `addreaction`, `removereaction`.

<!-- /generated:commands -->

## Automatic Message Watcher

The Reactions module includes a background message watcher at **handler group 8**.
When a user sends a text message in the chat, the bot scans the message text for configured
keywords (case-insensitive substring match) and sets the matching emoji reaction automatically.
Media captions are not scanned. A message that mentions @admin or @admins (as a separate word) also
goes to the Reports module, which files a report only when the message replies to another user's
message; either way it can still get a reaction. Only the first matching
keyword (in alphabetical order) is used to avoid rate limiting. The watcher runs silently and uses
`ext.ContinueGroups`, so it never stops later handler groups.

## Inline Help Callbacks

The help menu for Reactions includes inline keyboard buttons that show detailed
usage for each command using `reactions_help` prefixed callback data:

| Button | Action |
|--------|--------|
| "Add Reaction" | Shows `/addreaction` usage via `reactions_help\|v1\|action=add` |
| "Remove Reaction" | Shows `/removereaction` usage via `reactions_help\|v1\|action=remove` |
