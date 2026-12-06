---
title: Misc Commands
description: Complete guide to Misc module commands and features
---

# 🔧 Misc Commands

× /info: Get your user info, which can be used as a reply or by passing a User Id or Username.
× /id [user]: Get your ID, and the group's ID when used in a group. Pass a username or user ID, or reply to a message, to get that user's ID (a reply also shows forwarded-from, GIF and sticker IDs).
× /ping: Ping the Telegram Server!
× /tr <lang code> <text>: Translate the text. Reply to a message with /tr [lang code] to translate it (English if no code is given).
× /removebotkeyboard: Removes the stuck bot keyboard from your chat.
× /stat: Gets the count of the total number of messages in the chat.
× /tell <text>: (admin, groups only) Reply to a message to make the bot send <text> as a reply to it; your command message is deleted.
× /stickerid: Reply to a sticker to get its file ID.
× /zombies: Kick deleted accounts the bot knows about (admin).
× /github <user|user/repo>: Look up a GitHub user or repository.
× /wiki <search>: Search English Wikipedia.
× /ud <term>: Look up Urban Dictionary.
× /runs: A random quip.

<!-- generated:commands Misc (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/info` | show user info | Everyone | — | ❌ | ✅ |
| `/id` | show chat or user ID | Everyone | — | ❌ | ✅ |
| `/ping` | check the bot's response time | Everyone | — | ❌ | ✅ |
| `/stat` | count messages in the chat | Everyone | — | ❌ | ✅ |
| `/tell` | make the bot reply to a message with your text | Admins | — | ❌ | ❌ |
| `/tr` | translate a message | Everyone | — | ❌ | ✅ |
| `/removebotkeyboard` | remove a stuck bot keyboard | Everyone | — | ❌ | ❌ |
| `/stickerid` | get a sticker's file ID | Everyone | — | ❌ | ✅ |
| `/zombies` | kick deleted accounts | Admins | Ban Users | ❌ | ❌ |
| `/github` | look up a GitHub user or repo | Everyone | — | ❌ | ✅ |
| `/wiki` | search Wikipedia | Everyone | — | ❌ | ✅ |
| `/ud` | look up Urban Dictionary | Everyone | — | ❌ | ✅ |
| `/runs` | a random quip | Everyone | — | ❌ | ✅ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

`/help` also finds this module as: `extra`, `extras`, `stickerid`, `github`, `wiki`, `ud`, `runs`, `zombies`.

<!-- /generated:commands -->

## Required Permissions

- `/tell` must reply to another message. The bot deletes the command message
  and echoes the command arguments as a reply to the target message.
- `/zombies` works in groups only and kicks tracked members whose first name is
  empty or 'Deleted Account'.

## `/ping` Metrics

`/ping` reports three latency measurements:

| Metric | Source | Description |
|--------|--------|-------------|
| **API RTT** | `getMe` call | Baseline network round-trip to Telegram API |
| **Send msg** | `sendMessage` RTT | Full latency including Telegram message processing |
| **Overhead** | `Send - API RTT` | Estimated server-side processing overhead |

## `/stat` Details

- `/stat` is **group-only** (`RequireGroup`); in a private chat the bot replies that the command must be used in a group.
- The message count is **approximate**: it uses `MessageId + 1` of the received
  command message, which may differ from actual message count if messages were
  deleted by users or admins.
