---
title: Locks Commands
description: Complete guide to Locks module commands and features
---

# 🔒 Locks Commands

*Admin only:*
× /lock `<type> [type ...]`: Lock one or more lock types (see /locktypes).
× /unlock `<type> [type ...]`: Unlock one or more lock types.
× /locks: View Chat permission.
× /nightmode `<start> <end> <types|all>`: Also apply these lock types every day from start to end (24-hour HH:MM in the chat's /timezone; the window may cross midnight). `/nightmode off` turns it off; /nightmode alone shows it.

*User Commands:*
× /locktypes: Check available lock types!

Locks can be used to restrict a group's users.
Locking URLs will auto-delete all messages with URLs, locking stickers will delete all stickers, etc.
Locking bots will stop users who are neither admins nor approved from adding bots to the chat.

**Example:**
`/lock media`: this locks all the media messages in the chat.

<!-- generated:commands Locks (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/lock` | lock a message type | Admins | Admin | ✅ | ❌ |
| `/unlock` | unlock a message type | Admins | Admin | ✅ | ❌ |
| `/locks` | show current locks | Admins | Admin | ✅ | ✅ |
| `/locktypes` | list lockable types | Everyone | Admin | ✅ | ✅ |
| `/nightmode` | extra locks on a daily schedule | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/lock @mygroup sticker
/unlock @mygroup sticker
/locks "My Group"
/locktypes "My Group"
/nightmode 23:00 07:00 media,url
```

`/help` also finds this module as: `lock`, `unlock`, `nightmode`.

<!-- /generated:commands -->

## Usage Examples

### Basic Usage

```
/lock
/locks
/locktypes
/nightmode 23:00 07:00 media,url
/nightmode off
```

For detailed command usage, refer to the commands table above.

## Required Permissions

Disabling `/locktypes` also silences members querying that group from PM, without deleting their PM messages; admins remain exempt.

To enforce locks the bot needs:

- Delete messages
- Ban users
- Restrict users
- Pin messages (if applicable)

## Technical Notes

**Technical Notes**
- Lock enforcement is real-time
- Admins and approved users are exempt from all locks
- Locks persist across bot restarts
- Night mode adds its lock types to the day locks only inside its window, in the chat's timezone (`/timezone`, default UTC); it never changes the locks set with `/lock`. It cannot apply `bots`. A window crossing midnight runs past it; a start or end skipped by a daylight-saving jump takes effect at the next minute that exists
- Cache invalidated on updates
