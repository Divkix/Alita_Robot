---
title: Greetings Commands
description: Complete guide to Greetings module commands and features
---

# 👋 Greetings Commands

Welcome new members to your groups or say Goodbye after they leave!

*Admin Commands:*
× /setwelcome `<reply/text>`: Sets welcome text for group.
× /welcome `<yes/no/on/off/noformat>`: With no argument, shows the welcome settings and a preview of the welcome message. on/off enables or disables welcome; noformat shows the message as typed: formatting codes, button codes and placeholders, nothing rendered.
× /resetwelcome: Resets the welcome message to default.
× /setgoodbye `<reply/text>`: Sets goodbye text for group.
× /goodbye `<yes/no/on/off/noformat>`: With no argument, shows the goodbye settings and a preview of the goodbye message. on/off enables or disables goodbye; noformat shows the message as typed: formatting codes, button codes and placeholders, nothing rendered.
× /resetgoodbye: Resets the goodbye message to default.
× /cleanservice `<yes/no/on/off>`: Delete join and leave service messages, such as the 'x joined the group' notification.
× /cleanwelcome `<yes/no/on/off>`: Delete the old welcome message, whenever a new member joins.
× /cleangoodbye `<yes/no/on/off>`: Delete the old goodbye message, whenever a member leaves.
× /autoapprove `<yes/no/on/off>`: Automatically approve chat join requests.

Welcome and goodbye are **on by default**, including in the panel. Clean-welcome,
clean-goodbye, clean-service and automatic approval are off by default.

**Captcha Integration**
When Captcha module is enabled:
1. New members are muted upon joining
2. Captcha challenge sent instead of welcome
3. After verification, welcome message is sent
4. Failed verification applies captcha action

**Join Requests**
When the group requires admin approval to join and `/autoapprove` is off, the bot posts each join request in the group with the user's name and ID and **Approve**, **Decline** and **Ban** buttons. Only group admins can use them:
- Approve / Decline: both the admin and the bot need the **Invite Users** permission.
- Ban: both the admin and the bot need **Invite Users** and **Ban Users**. Ban bans the user and declines the request.

After an admin acts, the message is edited to show the result (or that the request was already handled or withdrawn). With Redis available, a repeat request from the same user within 5 minutes is not posted again. When `/autoapprove` is on, requests are approved immediately and no message is posted.

<!-- generated:commands Greetings (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/welcome` | show the welcome message or turn it on or off | Admins | — | ✅ | ❌ |
| `/setwelcome` | set the welcome message | Admins with Change Group Info | — | ✅ | ❌ |
| `/resetwelcome` | reset the welcome message | Admins with Change Group Info | — | ✅ | ❌ |
| `/goodbye` | show the goodbye message or turn it on or off | Admins | — | ✅ | ❌ |
| `/setgoodbye` | set the goodbye message | Admins with Change Group Info | — | ✅ | ❌ |
| `/resetgoodbye` | reset the goodbye message | Admins with Change Group Info | — | ✅ | ❌ |
| `/cleanwelcome` | delete the previous welcome message | Admins with Change Group Info | — | ✅ | ❌ |
| `/cleangoodbye` | delete the previous goodbye message | Admins with Change Group Info | — | ✅ | ❌ |
| `/cleanservice` | delete join and leave service messages | Admins with Change Group Info | Admin | ✅ | ❌ |
| `/autoapprove` | auto-approve join requests | Admins with Change Group Info | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/welcome @mygroup on
/setwelcome @mygroup Hello {first}!
/resetwelcome "My Group"
/goodbye @mygroup on
/setgoodbye @mygroup Bye {first}!
/resetgoodbye "My Group"
/cleanwelcome @mygroup on
/cleangoodbye @mygroup on
/cleanservice @mygroup on
/autoapprove @mygroup on
```

`/help` also finds this module as: `welcome`, `goodbye`, `greeting`.

<!-- /generated:commands -->

## Required Permissions

Join-request buttons: Approve/Decline need **Invite Users** (admin and bot); Ban also needs **Ban Users** (admin and bot).

The panel uses the same setting rights as the commands, with its additional caller-and-bot-admin
access gate. In particular, switching welcome or goodbye does not need
`can_change_info`; the three clean switches still need it.

**See the message as typed:** Append `noformat` to `/welcome` or `/goodbye`
(e.g., `/welcome noformat`) to see the stored message as you would type it:
formatting codes such as `*bold*`, `{placeholders}` left unfilled and buttons shown
as `[text](buttonurl://…)` codes instead of a keyboard. Nothing is rendered, so you
can copy it to edit it. Admin only, like the plain view.
