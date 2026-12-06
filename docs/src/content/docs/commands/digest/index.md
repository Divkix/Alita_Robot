---
title: Digest Commands
description: Complete guide to Digest module commands and features
---

# 📦 Digest Commands

**📊 Weekly digest**

The bot counts messages, joins and leaves in this chat every day, in UTC, and keeps the totals for a year. Admins can turn on a weekly digest that posts the previous week's totals, with the change from the week before, every Monday after 00:00 UTC. It goes to the log channel when this chat has one, otherwise to the group.

### Admin commands:

- `/digest`: Show whether the digest is on and where it goes.
- `/digest on`: Turn the weekly digest on.
- `/digest off`: Turn the weekly digest off.
- `/digest here`: Send the digest to this group.
- `/digest log`: Send the digest to the log channel (needs a log channel).
- `/digest now`: Preview this week so far with the same rendering as the digest.

The counts are kept per chat and never include message text.

<!-- generated:commands Digest (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/digest` | show the weekly digest state, turn it on or off, choose its destination, or preview it | Admins | Admin | ❌ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/digest now
```

<!-- /generated:commands -->

## Required Permissions

The digest itself is sent by the bot, which needs:

- Send messages (in the group, or in the log channel when the digest goes there)
