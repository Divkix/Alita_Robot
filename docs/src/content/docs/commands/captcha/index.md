---
title: Captcha Commands
description: Complete guide to Captcha module commands and features
---

# 🔐 Captcha Commands

Protect your group from bots and spammers with CAPTCHA verification!

Force new members to prove they're human by solving a simple challenge before they can send messages.

*Captcha Types:*
× Math: Solve simple arithmetic problems
× Text: Identify text shown in an image

*Admin Commands:*
× /captcha `<on/off>`: Enable or disable captcha verification
× /captchamode `<math/text>`: Set captcha type (math problems or text recognition)
× /captchajoin `<on/off>`: Verify join requests in private messages (default: off; no argument shows its state)
× /captchatime `<1-10>`: Set timeout in minutes (default: 2)
× /captchaaction `<kick/ban/mute>`: Set action for failed verification (default: kick)
× /captchamaxattempts `<1-3>`: Set maximum verification attempts (default: 2)

When enabled, new members are automatically muted until they complete the captcha.
Each captcha requires **two correct answers**: every correct answer sends a fresh
challenge, and only the second one completes verification.
If they fail or timeout, the configured action is taken.

**How It Works:**
1. When captcha is enabled, new members are automatically muted upon joining
2. A captcha challenge with four options is sent to the new member
3. The user must select the correct answer; a correct answer sends a fresh challenge
4. Two correct answers complete verification, and the user is unmuted
5. If they fail or timeout, the configured action is taken (kick, ban, or mute)

**Captcha Types:**
- **Math**: Solve simple arithmetic problems (addition, subtraction, multiplication)
- **Text**: Identify text shown in a distorted image

**Pending Messages Feature:**
When a user is completing the captcha, any messages they try to send are stored and deleted. Admins can:
- View what messages a user tried to send using `/captchapending`
- Clear stored messages using `/captchaclear`

This helps identify potential spam attempts before users complete verification.

## Join-request verification in PM

Use `/captchajoin on` for groups that require approval to join. This is independent
of `/captcha on`: either check can be enabled on its own. `/captchajoin` shows the
current state; `/captchajoin off` restores the existing auto-approval or admin-button flow.
The `/captcha` status and `/settings` summary also show this setting.

- Applicants receive a private captcha naming the group. It uses `/captchamode`,
  `/captchatime` and `/captchamaxattempts` (1-3 attempts, default 2), with a
  **5-minute maximum timeout**.
- Each private captcha also needs **two correct answers**; every correct answer
  sends a fresh challenge with four options, and incorrect answers count toward
  the same attempt limit.
- The request is approved even when `/autoapprove` is off. Users on the group's
  approved list are approved immediately without a challenge.
- Running out of time or attempts declines the request; `/captchaaction` does not
  apply. The applicant is not kicked, banned or muted for failing a join captcha.
- When `/spamdb` is enabled, its `ban` action bans and declines a listed applicant;
  `mute` declines them; `log` logs the match and still sends the challenge.
- If the bot cannot send the PM, it falls back to `/autoapprove` or the usual
  Approve / Decline / Ban buttons. A failed PM never declines the request.
- Admin buttons are shown only for that fallback. Captcha and spam-database
  outcomes are sent to the configured log channel.
- After approval, the normal welcome still appears. A recent successful join
  captcha skips the regular captcha, so the user does not solve it twice.

Telegram allows the bot to contact applicants for only five minutes, until their
request is processed, and only if another admin has not already contacted them.
The bot needs the **Invite users** permission to receive, approve and decline
requests. Join-request verification does not require restricting members.

<!-- generated:commands Captcha (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/captcha` | turn captcha for new members on or off | Admins | Admin | ✅ | ❌ |
| `/captchajoin` | turn private captcha for join requests on or off | Admins | — | ✅ | ❌ |
| `/captchamode` | captcha type: math or text | Admins | — | ✅ | ❌ |
| `/captchatime` | minutes to solve the captcha | Admins | — | ✅ | ❌ |
| `/captchaaction` | action on failure: kick, ban or mute | Admins | — | ✅ | ❌ |
| `/captchamaxattempts` | attempts allowed per captcha | Admins | Admin | ✅ | ❌ |
| `/captchapending` | show a pending user's stored messages | Admins | — | ✅ | ❌ |
| `/captchaclear` | clear a pending user's stored messages | Admins | — | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/captcha @mygroup on
/captchajoin @mygroup on
/captchamode @mygroup text
/captchatime @mygroup 5
/captchaaction @mygroup mute
/captchamaxattempts @mygroup 3
/captchapending -1001234567890 @username
/captchaclear -1001234567890 @username
```

<!-- /generated:commands -->

## Usage Examples

### Basic Usage

```
/captcha
/captchaaction
/captchaclear
/captchajoin on
```

For detailed command usage, refer to the commands table above.

## Required Permissions

Changing captcha settings requires a group admin. `/captcha` and
`/captchamaxattempts` additionally require the bot to be an admin. Configuration
does not require the caller's or bot's `can_restrict_members` right; the panel
uses the same policy within its caller-and-bot-admin access gate. Turning captcha
off through a command, button or panel releases the members pending captcha holds.

The following bot rights are needed to perform verification actions, not to save
the settings:

**Bot Requirements:**
- Ban users (for kick/ban actions)
- Restrict members (for muting during verification)
- Delete messages (for cleaning up captcha messages)

**Captcha Refresh:**
- Available for image-based captchas (math image and text modes)
- Users can refresh up to **3 times** with a **5-second cooldown** between refreshes
- Refreshes generate a new captcha image without resetting the attempt counter

**Orphaned Captcha Recovery:**
On bot restart, any pending captcha attempts are automatically processed:
- Expired attempts: failure action is applied (kick/ban/mute)
- Still-valid attempts: the existing challenge is retained and its remaining timeout is rescheduled
- Incomplete attempts that never received a Telegram message are removed and the user's chat permissions are restored

Messages intercepted while verification is pending are deleted. After a
successful answer, the bot sends a summary of their types and count; it does
not replay their original contents.

**Failure Actions:**
- `kick` - Remove the user while allowing them to rejoin
- `ban` - Permanently ban the user
- `mute` - Keep the user muted for 24 hours
