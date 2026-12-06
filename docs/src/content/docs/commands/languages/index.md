---
title: Languages Commands
description: Complete guide to Languages module commands and features
---

# Languages Commands

Not able to change language of the bot?
Easily change by using this module!

Just type /lang and use inline keyboard to choose a language for yourself or your group.

In PM, an admin connected to a group can use /lang group to change that group's language.

You can help us bring bot to more languages by helping on [Crowdin](https://crowdin.com/project/alita_robot)

**How It Works**
- **Private Chats:** Any user can change their personal language
- **Group Chats:** Only admins can change the group language

Language preferences are cached for performance and stored separately for users and groups.

<!-- generated:commands Languages (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/lang` | change the bot language for you or the group | Everyone | — | ❌ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

`/help` also finds this module as: `language`, `lang`.

<!-- /generated:commands -->

## Usage Examples

### Open language selection

```
/lang
```

The language selection uses an inline keyboard callback. After sending `/lang`, tap the button for your preferred language -- you do not need to type language codes.

## Required Permissions

- **Private chats:** Any user can change their own language
- **Group chats:** Only admins can change the group language
- **Connected group from PM:** `/lang group` uses the current connection and requires group admin. It does not accept a named group argument; plain `/lang` in PM still shows your personal language.
