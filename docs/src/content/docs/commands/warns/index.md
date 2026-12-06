---
title: Warns Commands
description: Complete guide to Warns module commands and features
---

# 📦 Warns Commands

Keep your members in check with warnings; stop them getting out of control!
If you're looking for automated warnings, read about the blacklist module!

*User Commands:*
- /warns [user]: See your own warnings, or another user's.

*Admin Commands:*
- /warn <reason>: Warn a user.
- /dwarn <reason>: Warn a user by reply, and delete their message.
- /swarn <reason>: Warn a user and delete your command message; the warning is still posted.
- /rmwarn: Remove a user's latest warning.
- /resetwarns: Reset all of a user's warnings to 0.
- /resetallwarns: Delete all the warnings in a chat. All users return to 0 warns. (creator only)
- /warnings: Get the chat's warning settings.
- /setwarnmode <ban/kick/mute/tban/tmute> [time]: Set the chat's warn mode. Timed modes require a duration; ban, kick and mute ignore any extra duration and clear the stored duration.
- /setwarntime <time/off>: Set how long a warn counts, e.g. 30d; off keeps warns forever. Warns issued before the bot recorded warn times never expire; /resetwarns removes them.
- /setwarnlimit <number>: Set the number of warnings before users are punished.

*Examples*
- Warn a user.
-> `/warn @user For disobeying the rules`

**Default Settings:**
- **Default warn limit:** 3 warnings
- **Default warn mode:** mute
- **Default warn expiry:** off (warns never expire)

**Available Warn Modes:**
- `ban` - Permanently ban the user from the chat
- `kick` - Kick the user (they can rejoin)
- `mute` - Mute the user (cannot send messages)
- `tban` - Ban the user for the time given with the mode, e.g. `/setwarnmode tban 1d`
- `tmute` - Mute the user for the time given with the mode, e.g. `/setwarnmode tmute 2h`

**Warnings That Delete Messages:**
- `/swarn` - Delete your command; the warning is still posted
- `/dwarn` - Delete the user's message and warn them

<!-- generated:commands Warns (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/warn` | warn a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/swarn` | warn and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dwarn` | warn and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/warns` | show a user's warnings | Everyone | — | ✅ | ✅ |
| `/rmwarn`, `/unwarn` | remove a user's last warning | Admins | Admin | ✅ | ❌ |
| `/resetwarns`, `/resetwarn` | reset a user's warnings | Admins | Admin | ✅ | ❌ |
| `/resetallwarns` | reset all warnings in the chat | Group owner | — | ✅ | ❌ |
| `/warnings` | show warn settings | Admins | Admin | ✅ | ❌ |
| `/setwarnlimit` | warnings before punishment | Admins | Admin | ✅ | ❌ |
| `/setwarntime` | how long a warn counts | Admins | Admin | ✅ | ❌ |
| `/setwarnmode` | punishment: ban, kick, mute, tban or tmute | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/warn @username spam
/swarn @username spam
/warns @username
/rmwarn @username
/resetwarns @username
/resetallwarns @mygroup
/warnings @mygroup
/setwarnlimit @mygroup 5
/setwarntime @mygroup 30d
/setwarnmode @mygroup mute
```

`/help` also finds this module as: `warn`, `warning`, `warnings`.

<!-- /generated:commands -->

## Technical Notes

**Notes:**
- When a user reaches the warn limit, the configured action (ban/kick/mute/tban/tmute) is applied automatically
- Warning reasons are stored and displayed when checking a user's warns
- The `/warns` command is the only command in this module that can be disabled by admins
- Anonymous channel posts cannot be warned
- Admins cannot be warned
