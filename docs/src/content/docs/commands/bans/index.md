---
title: Bans Commands
description: Complete guide to Bans module commands and features
---

# 🔨 Bans Commands

Sometimes users can be annoying and you might want to remove them from your chat, this module exactly helps you to deal with that!.
Ban/kick users from your chat, and unban them later on if they're behaving themselves.

*User Commands:*
× /kickme: kicks the user who issued the command.
× /banme: bans the user who issued the command.

*Ban Commands* (Admin only):
× /ban <userhandle>: bans a user. (via handle, or reply)
× /sban <userhandle>: bans a user silently, does not send message to group and also deletes your command. (via handle, or reply)
× /dban: bans a user and deletes the replied message. (reply only)
× /tban <userhandle> x(m/h/d/w): bans a user for `x` time. (via handle, or reply). m = minutes, h = hours, d = days, w = weeks.
× /unban <userhandle>: unbans a user. (via handle, or reply)
× /unbanall: owner-only confirmation to unban known users.
× /baninfo <userhandle>: shows the ban I recorded for a user: who banned them, when, why, what caused it and until when. (via handle, or reply)
× /banlist [search]: lists the bans I recorded that are still in force, newest first, 10 per page. A search keeps the users whose ID, username or name matches it.

*Kick Commands* (Admin only):
× /kick <userhandle>: kicks a user. (via handle, or reply)
× /skick <userhandle>: kicks a user silently and deletes your command.
× /dkick: kicks a user and deletes the replied message. (reply only)

*Restrict Commands:* (Admin only)
× /restrict: Shows an InlineKeyboard to choose options from kick, ban and mute
× /unrestrict: Shows an InlineKeyboard to choose options from unmute and unban.

<!-- generated:commands Bans (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/ban` | ban a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/sban` | ban silently and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dban` | ban and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/tban` | ban for a time (m/h/d/w) | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unban` | unban a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/kick` | kick a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/skick` | kick silently and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dkick` | kick and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/kickme` | kick yourself | Everyone | Ban Users | ❌ | ✅ |
| `/banme` | ban yourself | Everyone | Ban Users | ❌ | ✅ |
| `/restrict` | pick kick, ban or mute from buttons | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unrestrict` | pick unmute or unban from buttons | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unbanall` | unban all known users (owner only) | Group owner | Ban Users | ✅ | ❌ |
| `/baninfo` | show a user's ban record | Admins with Ban Users | — | ✅ | ❌ |
| `/banlist` | list the open bans | Admins with Ban Users | — | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/ban @username spam
/sban @username
/tban @username 1d spam
/unban @username
/kick @username
/skick @username
/restrict @username
/unrestrict @username
/unbanall "My Group"
/baninfo @username
/banlist spam
```

`/help` also finds this module as: `ban`, `kick`, `dkick`, `restrict`, `kickme`, `unrestrict`, `sban`, `dban`, `tban`, `unban`, `skick`, `banme`, `unbanall`, `baninfo`, `banlist`.

<!-- /generated:commands -->
