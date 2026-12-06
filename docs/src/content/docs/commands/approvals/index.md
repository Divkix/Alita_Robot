---
title: Approvals Commands
description: Complete guide to Approvals module commands and features
---

# 📦 Approvals Commands

**👤 Approvals**

Grant trusted members immunity from automated anti-spam measures without making them admins.

**Admin Commands:**

- `/approve <reply/username/mention/userid> [reason]`
- `/unapprove <reply/username/mention/userid>`
- `/approval <reply/username/mention/userid>`
- `/approved`: List all approved users
- `/unapproveall`: Remove all approvals (creator only)

Approved users are exempt from: antiflood, antiraid, blacklists, locks, CAPTCHA, and the AI spam filter.

<!-- generated:commands Approvals (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/approve` | exempt a user from antiflood, antiraid, blacklists, locks, captcha and the AI spam filter | Admins | Admin | ✅ | ❌ |
| `/unapprove` | remove a user's approval | Admins | Admin | ✅ | ❌ |
| `/approval` | check whether a user is approved | Admins | Admin | ✅ | ❌ |
| `/approved` | list approved users | Admins | Admin | ✅ | ❌ |
| `/unapproveall` | remove all approvals (creator only) | Group owner | — | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/approve -1001234567890 @username
/unapprove -1001234567890 @username
/approval -1001234567890 @username
/approved "My Group"
/unapproveall -1001234567890
```

`/help` also finds this module as: `approval`, `approve`, `unapprove`.

<!-- /generated:commands -->

## Usage Examples

### Basic Usage

```text
/approve @username trusted member
/approval @username
/approved
```

For detailed command usage, refer to the commands table above.
