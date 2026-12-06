---
title: Federations Commands
description: Complete guide to Federations module commands and features
---

# 🛡️ Federations Commands

Federations share a ban list across groups you own.

### Owner (PM):
- `/newfed <name>`: Create a federation (one per user).
- `/renamefed <name>`: Rename your federation.
- `/delfed`: Delete your federation (confirm).
- `/fedpromote /feddemote <user>`: Promote or demote a federation admin (reply, ID or @username).
- `/fedreason on/off`: Require a reason for fbans.
- `/fednotif on/off`: PM the owner on fbans.
- `/subfed /unsubfed <fed_id>`: Subscribe to or unsubscribe from another federation's bans (max 5).
- `/fedsubs`: List the federations yours subscribes to.
- `/fbanlist [csv|json|minicsv]`: Export fbans.
- `/importfbans`: Import from a replied CSV/JSON file.
- `/unsetfedlog`: Clear the federation log chat.

### Owner (in a group):
- `/setfedlog`: Make this group your federation's log chat.

### Group owner:
- `/joinfed <fed_id>`: Join this chat to a federation.
- `/leavefed`: Leave the federation.

### Group admins:
- `/quietfed on/off`: Suppress passive fban notices.

### Fed admins:
- `/fban <user> [reason]`: Ban a user across the federation (in a fed group; the owner can also use it in PM).
- `/unfban /funban <user>`: Lift a federation ban.
- `/feddemoteme <fed_id>`: Step down as a federation admin.

### Anyone:
- `/fedstat /fbanstat [user] [fed_id]`: Check a user's fbans (yours by default); with a fed_id, show that ban's reason.
- `/fedinfo [fed_id]`: Show federation info.
- `/fedadmins [fed_id]`: List a federation's admins.
- `/chatfed`: Show this group's federation (groups only).
- `/myfeds`: List the federations you own or admin.

<!-- generated:commands Federations (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/newfed` | create a federation | Everyone | — | ❌ | ❌ |
| `/renamefed` | rename your federation | Everyone | — | ❌ | ❌ |
| `/delfed` | delete your federation | Federation owner | — | ❌ | ❌ |
| `/fedinfo` | show federation info | Everyone | — | ❌ | ✅ |
| `/fedadmins` | list federation admins | Everyone | — | ❌ | ✅ |
| `/fedpromote` | make a user a federation admin | Federation owner | — | ❌ | ❌ |
| `/feddemote` | remove a federation admin | Federation owner | — | ❌ | ❌ |
| `/feddemoteme` | step down as federation admin | Everyone | — | ❌ | ❌ |
| `/joinfed` | join this chat to a federation | Group owner | — | ❌ | ❌ |
| `/leavefed` | leave the federation | Group owner | — | ❌ | ❌ |
| `/chatfed` | show this chat's federation | Everyone | — | ❌ | ✅ |
| `/myfeds` | list your federations | Everyone | — | ❌ | ❌ |
| `/fban` | ban a user across the federation | Federation owner and admins | — | ❌ | ❌ |
| `/unfban`, `/funban` | lift a federation ban | Federation owner and admins | — | ❌ | ❌ |
| `/fedstat`, `/fbanstat` | check a user's federation bans | Everyone | — | ❌ | ✅ |
| `/fedreason` | require a reason for fbans | Federation owner | — | ❌ | ❌ |
| `/fednotif` | notify the owner of fbans in PM | Federation owner | — | ❌ | ❌ |
| `/quietfed` | hide passive fban notices in this chat | Admins | — | ❌ | ❌ |
| `/subfed` | subscribe to another federation's bans | Federation owner | — | ❌ | ❌ |
| `/unsubfed` | unsubscribe from a federation | Federation owner | — | ❌ | ❌ |
| `/fedsubs` | list subscribed federations | Federation owner | — | ❌ | ✅ |
| `/fbanlist` | export the fban list | Federation owner | — | ❌ | ❌ |
| `/importfbans` | import fbans from a replied file | Federation owner | — | ❌ | ❌ |
| `/setfedlog` | set the federation log chat | Federation owner | — | ❌ | ❌ |
| `/unsetfedlog` | remove the federation log chat | Federation owner | — | ❌ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

`/help` also finds this module as: `fed`, `feds`, `fban`, `unfban`, `newfed`, `joinfed`.

<!-- /generated:commands -->

## Required Permissions

- `/newfed` works in PM, one federation per user; `/renamefed` renames the federation you own.
- `/fban`, `/unfban` and `/funban` in a member group act on its federation; in PM they act on the federation you own.

**Bot Requirements:**
- Ban users in every member chat, to enforce fbans
