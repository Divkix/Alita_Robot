---
title: Pins Commands
description: Complete guide to Pins module commands and features
---

# 📦 Pins Commands

All the pin-related commands can be found here; keep your chat up to date on the latest news with a simple pinned message!

*User commands:*
× /pinned: Get the current pinned message.

*Admin commands:*
× /pin: Pin the message you replied to. Add 'loud', 'notify', or 'violent' to send a notification to group members.
× /pinned: Gets the latest pinned message in the current Chat.
× /permapin <text>: Pin a custom message through the bot. This message can contain markdown, buttons, and all the other cool features.
× /unpin: Unpin the current pinned message. If used as a reply, unpins the replied-to message.
× /unpinall: Unpins all pinned messages.
× /antichannelpin <yes/no/on/off>: Don't let telegram auto-pin linked channels. If no arguments are given, show the current setting.
× /cleanlinked <yes/no/on/off>: Delete messages sent by the linked channel.

**Features:**

**Anti-Channel Pin:**
When enabled, the bot will automatically unpin any message that gets auto-pinned by a linked channel. This is useful when you want to maintain control over what gets pinned in your group.

**Clean Linked:**
When enabled, the bot will automatically delete any messages sent to the group from the linked channel. This keeps your group chat clean from cross-posted channel content.

**Permapin:**
Create custom pinned messages with:
- Text with HTML/Markdown formatting
- Inline buttons with URLs
- Media attachments (photos, documents, stickers, audio, video, voice notes, video notes)

**Supported via Connection:**
The following commands work when connected to a chat via `/connect`:
- `/antichannelpin`
- `/cleanlinked`

<!-- generated:commands Pins (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/pin` | pin the replied message | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/unpin` | unpin a message | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/unpinall` | unpin all messages | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/pinned` | show the pinned message | Everyone | Admin | ❌ | ❌ |
| `/permapin` | pin a custom message from the bot | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/antichannelpin` | stop auto-pins from the linked channel | Admins | Admin | ✅ | ❌ |
| `/cleanlinked` | delete linked channel posts | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/antichannelpin @mygroup on
/cleanlinked @mygroup on
```

`/help` also finds this module as: `antichannelpin`, `cleanlinked`, `pins`.

<!-- /generated:commands -->

## Required Permissions

`/antichannelpin` and `/cleanlinked` check the bot's admin status before yours, also from PM. Neither needs **Pin Messages** to change the setting; `/cleanlinked` needs the bot's **Delete Messages** permission to delete linked-channel posts, otherwise those posts are left in place.

## Technical Notes

**Notes:**
- The `/unpinall` command shows a confirmation dialog before unpinning all messages
- Permapin supports text, photos, documents and GIFs, stickers, audio, voice messages, videos and video notes; other message types (polls, locations, contacts, dice, etc.) are rejected
- Anti-channel pin and clean linked settings are stored per-chat and persist across bot restarts

**Required Permissions:**
**Bot:** Must be admin with "Pin Messages" permission (and "Delete Messages" for `/cleanlinked`)
**User:** Most commands require admin with "Pin Messages" permission
