---
title: Disabling Commands
description: Complete guide to Disabling module commands and features
---

# ❌ Disabling Commands

This module allows you to disable some commonly used commands, So, no one can use them. It'll also allow you to autodelete them, stopping people from blue texting.

*User commands*:
× /disableable: List all disableable commands.
× /disabled: List the disabled commands in this chat.

*Admin commands*:
× /disable `<commandname>`: Stop users from using commandname in this group.
× /enable `<commandname>`: Allow users to use commandname in this group again.
× /disabledel `<yes/no/on/off>`: Delete disabled commands when used by non-admins.

Note:
When disabling a command, the command only gets disabled for non-admins. All admins can still use those commands.
Disabled commands are still accessible through the /connect feature. If you would be interested to see this disabled too, let me know in the support chat.

**Key Features:**
- Disable specific bot commands for non-admin users
- Admins can always bypass disabled commands
- Optional automatic deletion of disabled command messages
- Support for disabling multiple commands at once

**Disable Multiple Commands:**
`/disable adminlist rules info`
Disables `/adminlist`, `/rules`, and `/info` commands at once.

**Toggle Command Deletion:**
`/disabledel on` - Disabled messages will now be deleted.
`/disabledel off` - Disabled messages will no longer be deleted.
`/disabledel` - Check the current deletion setting.

<!-- generated:commands Disabling (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/disable` | disable a command for members | Admins | Admin | ✅ | ❌ |
| `/enable` | re-enable a command | Admins | Admin | ✅ | ❌ |
| `/disableable` | list commands that can be disabled | Everyone | — | ❌ | ❌ |
| `/disabled` | list disabled commands | Everyone | Admin | ✅ | ✅ |
| `/disabledel` | delete disabled commands sent by members | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/disable @mygroup rules
/enable @mygroup rules
/disabled "My Group"
/disabledel @mygroup on
```

`/help` also finds this module as: `disable`, `enable`.

<!-- /generated:commands -->

## Technical Notes

**Important Notes:**
- **Admin Bypass:** Disabled commands only affect non-admin users. All admins can still use any command.
- **Only listed commands:** `/disable` accepts only the commands `/disableable` lists. Backup's `/export`, `/import` and `/reset` are not on that list; rows that older releases stored for `/export` or `/import` are deleted on upgrade and skipped when a backup is imported.
- **Connection Support:** Disabled commands are still accessible through the `/connect` feature for connected chats.
- **Multiple Commands:** Both `/disable` and `/enable` support multiple command names in a single message.
