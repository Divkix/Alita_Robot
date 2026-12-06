---
title: Mutes Commands
description: Complete guide to Mutes module commands and features
---

# 📦 Mutes Commands

Sometimes users can be annoying and you might want to restrict them from sending a message to chat, this module is here to help, you can use this module to mute members in your group.

*Mute Commands:* (Admin only)
× /mute <userhandle>: mutes a user, (via a handle, or reply)
× /smute <userhandle>: mutes a user silently, does not send a message to the group, and also deletes your command. (via a handle, or reply)
× /dmute [reason]: mutes the sender of the replied message and deletes that message. (reply only)
× /tmute <userhandle> x(m/h/d/w): mutes a user for `x` time. (via a handle, or reply). m = minutes, h = hours, d = days, w = weeks.
× /unmute <userhandle>: unmutes a user. (via a handle, or reply)

**Time Format for Temporary Mutes:**
- `m` = minutes (e.g., `30m`)
- `h` = hours (e.g., `2h`)
- `d` = days (e.g., `1d`)
- `w` = weeks (e.g., `1w`)

A unit suffix is required. Valid examples: `30m`, `1h`, `7d`, `2w`.

**Mute Variants:**
- `/mute` - Standard mute with optional reason
- `/smute` - Silent mute (deletes your command message)
- `/dmute` - Delete-mute (mutes user and deletes their message)
- `/tmute` - Temporary mute with specified duration

**Required Permissions:**
**Admin only commands.** Users executing these commands must have:
- Admin status in the chat
- Permission to restrict members
- Permission to delete messages (for /smute and /dmute)

The bot must also have admin privileges with permission to restrict members, plus permission to delete messages for /smute and /dmute.

<!-- generated:commands Mutes (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/mute` | mute a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/smute` | mute silently and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dmute` | mute and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/tmute` | mute for a time (m/h/d/w) | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unmute` | unmute a user | Admins with Ban Users | Ban Users | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/mute @username
/smute @username
/tmute @username 30m
/unmute @username
```

`/help` also finds this module as: `mute`, `unmute`, `tmute`, `smute`, `dmute`.

<!-- /generated:commands -->
