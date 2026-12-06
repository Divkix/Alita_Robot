---
title: Antiflood Commands
description: Complete guide to Antiflood module commands and features
---

# 🌊 Antiflood Commands

You know how sometimes, people join, send 100 messages, and ruin your chat? With antiflood, that happens no more!

Antiflood allows you to take action on users that send more than x messages with no gap longer than 60 seconds between them (other members' messages don't reset the count). Actions are: ban/kick/mute/tban/tmute.

*User commands*:
× /flood: Get the current antiflood settings.

*Admin commands*:
× /setflood `<number/off/no>`: Set the number of messages after which to take action on a user. Valid range is **3-100**. Set to '0', 'off', 'no', or 'false' to disable.
× /setfloodmode `<action type> [duration]`: Choose which action to take on a user who has been flooding. Options: ban/kick/mute/tban/tmute. Temporary actions require a duration, such as `/setfloodmode tmute 10m` or `/setfloodmode tban 1d`.
× /delflood `<yes/no/on/off>`: If you want bot to delete messages flooded by user.

<!-- generated:commands Antiflood (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/flood` | show the antiflood settings | Everyone | Admin | ✅ | ✅ |
| `/setflood` | messages allowed (no gap over 60 s) before action (off to disable) | Admins | Admin | ✅ | ❌ |
| `/setfloodmode` | action on flooders: ban, kick, mute, or tban/tmute with a required duration (e.g. tmute 10m) | Admins | Admin | ✅ | ❌ |
| `/delflood`, `/clearflood` | delete flooded messages too | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/flood "My Group"
/setflood @mygroup 10
/setfloodmode @mygroup tmute 10m
/delflood @mygroup on
```

`/help` also finds this module as: `flood`, `clearflood`.

<!-- /generated:commands -->

## Usage Examples

### Basic Usage

```
/delflood
/flood
/setflood
/setfloodmode tmute 10m
/setfloodmode tban 1d
/setfloodmode ban
```

For detailed command usage, refer to the commands table above.

## Required Permissions

To act on flooders the bot needs:

- Delete messages
- Ban users (for kick/ban/tban actions)
- Restrict users (for mute/tmute actions)

A group's disabled `/flood` also applies when members query it from PM; admins remain exempt and PM messages are never deleted.

**Defaults:**
- Flood action defaults to **mute** if not explicitly set
- Message deletion on flood (`/delflood`) defaults to **off**; when off, only the message that triggers antiflood is deleted, and when on, every tracked message of the flood is deleted
- Temporary actions require a duration from **1 minute to 366 days**, using `m`, `h`, `d`, or `w`. Switching to ban, kick, or mute clears the duration; any extra duration argument on these commands is ignored.
- Older temporary-action settings without a usable duration keep the **one-hour** fallback. Temporary actions do not punish channel senders.

## Technical Notes

**Default Behavior**
Antiflood is **disabled by default**. You must explicitly enable it using `/setflood &lt;number&gt;`.
