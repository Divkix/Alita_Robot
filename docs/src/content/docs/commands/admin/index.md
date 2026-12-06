---
title: Admin Commands
description: Complete guide to Admin module commands and features
---

# 👑 Admin Commands

Make it easy to promote and demote users with the admin module!

*User Commands:*
× /adminlist: List the admins in the current chat.

*Admin Commands:*
× /promote `<reply/username/mention/userid>` `[title]`: Promote a user, optionally with a custom admin title (max 16 characters).
× /demote `<reply/username/mention/userid>`: Demote a user.
× /title `<reply/username/mention/userid>` `<custom title>`: Set custom title for user
× /setgtitle `<title>`: Change the group title.
× /setgpic: Reply to a photo to set it as the group picture.
× /setgdesc `[text]`: Change the group description.
× /invitelink: Get the chat's invite link.
× /anonadmin `<on/off>`: on lets anonymous admins act without confirming; off (default) makes them confirm with a button (group owner only).
× /admincache: Reload the admin list. Requires your current group-admin status, then the bot's admin status; an outdated admin list cannot block newly promoted admins or allow removed admins. Also works from PM for a named or connected group.
× /clearadmincache: Clear the cached admin list.
× /timezone `[name]`: Show or set the chat's timezone as an IANA name such as Asia/Kolkata (default UTC).
× /ephemeral `<on/off>`: on shows what I would otherwise send you to PM for (private rules, private notes, the /help button) only to the member who asked, in the group; off (default) keeps the PM button. I must be an admin.

**Anonymous Admin Support**

The `/anonadmin` command allows group owners to toggle anonymous admin recognition:
`/anonadmin on` - Trust anonymous admins without verification
`/anonadmin off` - Require button verification (default)

When disabled (the default), the bot asks for button verification before running admin actions from anonymous accounts.

**How Anonymous Admin Verification Works:**
1. Bot detects sender is GroupAnonymousBot
2. Original message cached with 20-second TTL
3. "Click to prove admin" button sent to chat
4. Clicking user verified as admin, command executed
5. Button expires after 20 seconds if not verified

**Supported Commands:**
Admin: /promote, /demote, /title, /setgtitle, /setgpic, /setgdesc
Bans: /ban, /dban, /sban, /tban, /unban, /baninfo, /banlist, /kick, /dkick, /skick, /restrict, /unrestrict
Mutes: /mute, /smute, /dmute, /tmute, /unmute
Pins: /pin, /unpin, /permapin, /unpinall
Purges: /purge, /del, /purgefrom, /purgeto
Warns: /warn, /swarn, /dwarn

<!-- generated:commands Admin (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/adminlist` | list the chat's admins | Everyone | Admin | ✅ | ✅ |
| `/promote` | promote a user to admin | Admins with Add New Admins | Add New Admins | ❌ | ❌ |
| `/demote` | demote an admin | Admins with Add New Admins | Add New Admins | ❌ | ❌ |
| `/title` | set an admin's custom title | Admins with Add New Admins | Add New Admins | ❌ | ❌ |
| `/invitelink` | get the chat's invite link | Everyone in public groups; elsewhere admins with Invite Users via Link | Invite Users via Link (private groups) | ✅ | ❌ |
| `/anonadmin` | trust anonymous admins (on) or make them confirm with a button (off) | Everyone can view; the group owner changes it | Admin | ✅ | ❌ |
| `/admincache` | reload the admin list | Admins | Admin | ✅ | ❌ |
| `/clearadmincache` | clear the cached admin list | Admins | Admin | ✅ | ❌ |
| `/setgtitle`, `/setgrouptitle` | change the group title | Admins with Change Group Info | Change Group Info | ✅ | ❌ |
| `/setgpic`, `/setgrouppic` | set the replied photo as the group picture | Admins with Change Group Info | Change Group Info | ❌ | ❌ |
| `/setgdesc`, `/setgroupdesc`, `/setdescription` | change the group description | Admins with Change Group Info | Change Group Info | ✅ | ❌ |
| `/timezone` | show or set the chat's timezone | Admins with Change Group Info | — | ✅ | ❌ |
| `/ephemeral` | show private answers only to the asker, in the group | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/adminlist @mygroup
/invitelink "My Group"
/anonadmin @mygroup on
/admincache @mygroup
/clearadmincache @mygroup
/setgtitle @mygroup New title
/setgdesc -1001234567890 Group rules are pinned
/timezone Asia/Kolkata
/ephemeral on
```

`/help` also finds this module as: `admins`, `promote`, `demote`, `title`, `setgtitle`, `setgpic`, `setgdesc`, `timezone`, `ephemeral`.

<!-- /generated:commands -->

## Technical Notes

**Security Notes**
- All user-controlled input is HTML-escaped to prevent injection attacks
- Admin permission changes run with proper error handling and panic recovery
