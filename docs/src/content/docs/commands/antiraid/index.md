---
title: Antiraid Commands
description: Complete guide to Antiraid module commands and features
---

# 📦 Antiraid Commands

Protect your group from spam-join attacks with AntiRaid.
## Admin Commands:
/antiraid: Show current state + enable/disable buttons.
/antiraid on: Enable raid mode for configured time.
/antiraid <duration>: Enable for custom duration (e.g. 90s, 30m, 3h, 1w). A unit (s, m, h, d or w) is required.
/antiraid off: Disable raid mode immediately.
/raidtime <time>: Set raid duration from 1 second to 366 days (default: 6h). Supports s, m, h, d, w (e.g. 90s, 30m, 6h, 1d, 1w); a bare number is rejected.
/raidactiontime <time>: Set temp-ban duration from 30 seconds to 366 days (default: 1h). Supports s, m, h, d, w (e.g. 90s, 30m, 1h, 1d); a bare number is rejected.
/autoantiraid <N>: Auto-enable if N+ joins/min.
/autoantiraid off: Disable auto-trigger.

<!-- generated:commands AntiRaid (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/antiraid` | show, enable or disable raid mode | Admins | Admin | ✅ | ✅ |
| `/raidtime` | set how long raid mode lasts | Admins | Admin | ✅ | ❌ |
| `/raidactiontime` | set the temp-ban length during a raid | Admins | Admin | ✅ | ❌ |
| `/autoantiraid` | auto-enable raid mode after N joins per minute | Admins | Admin | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/antiraid @mygroup on
/raidtime @mygroup 6h
/raidactiontime @mygroup 1h
/autoantiraid @mygroup 10
```

`/help` also finds this module as: `antiraid`, `raid`.

<!-- /generated:commands -->

## Settings Panel

The settings panel accepts the same bounds as `/raidtime` and `/raidactiontime`.
