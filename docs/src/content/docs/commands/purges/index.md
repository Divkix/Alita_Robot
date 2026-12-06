---
title: Purges Commands
description: Complete guide to Purges module commands and features
---

# 🧹 Purges Commands

*Admin only:*
- /purge <reason>: deletes all messages between this and the replied-to message. The reason is optional and is shown in the confirmation.
- /del: deletes the message you replied to.

*Examples*:
- Delete all messages from the replied message, until now.
-> `/purge`

**Range Deletion with purgefrom/purgeto:**
When you need more control over the deletion range:

1. Reply to the **first** message in the range:
`/purgefrom`
The bot will confirm the message is marked (expires after 30 seconds).
Only one mark can be active per chat. It is shared by all admins, so another /purgefrom is refused until /purgeto is used or the 30-second mark expires, and any admin's /purgeto uses it.

2. Reply to the **last** message in the range:
`/purgeto` (optionally followed by a reason, shown in the confirmation)
All messages between the two markers (inclusive) will be deleted.

This is useful when you can't easily scroll to the starting point or need to verify the range before deletion.

**Limits and Restrictions:**
- **Maximum messages per purge:** 1000 messages
- **Message age limit:** Messages older than 48 hours may not be deletable (Telegram API restriction)
- **Permissions required:** Both the user and the bot must have "Delete Messages" permission

<!-- generated:commands Purges (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/del` | delete the replied message | Admins with Delete Messages | Delete Messages | ❌ | ❌ |
| `/purge` | delete everything from the replied message on | Admins with Delete Messages | Delete Messages | ❌ | ❌ |
| `/purgefrom` | mark where a range delete starts | Admins with Delete Messages | Delete Messages | ❌ | ❌ |
| `/purgeto` | delete up to the replied message | Admins with Delete Messages | Delete Messages | ❌ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

`/help` also finds this module as: `purge`, `del`.

<!-- /generated:commands -->

## Usage Examples

### Basic Usage

```
/del
/purge
/purge spam cleanup
/purgefrom
```

For detailed command usage, refer to the commands table above.

## Technical Notes

**Notes:**
- The `/purgefrom` marker expires after 30 seconds if not followed by `/purgeto`
- Deleting large ranges uses concurrent processing for better performance
- Status messages (showing how many messages were deleted) auto-delete after 3 seconds
- The bot handles already-deleted messages gracefully without errors
