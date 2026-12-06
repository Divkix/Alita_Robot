---
title: Command Reference
description: Complete reference of all Alita Robot commands
---

# Command Reference

Every command the bot registers, with who can use it and the admin rights the bot needs. The tables are generated from the code: each module page holds its own table, and this page collects them.

<!-- generated:commands all (make generate-docs writes this block) -->

202 commands (234 names with aliases) in 34 modules.

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

## [Admin](/commands/admin/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/adminlist` | list the chat's admins | Everyone | Admin | ✅ | ✅ |
| `/promote` | promote a user to admin | Admins with Add New Admins | Add New Admins | ❌ | ❌ |
| `/demote` | demote an admin | Admins with Add New Admins | Add New Admins | ❌ | ❌ |
| `/title` | set an admin's custom title | Admins with Add New Admins | Add New Admins | ❌ | ❌ |
| `/invitelink` | get the chat's invite link | Everyone in public groups; elsewhere admins with Invite Users via Link | Invite Users via Link (private groups) | ✅ | ❌ |
| `/anonadmin` | trust anonymous admins (on) or make them confirm with a button (off) | Everyone can view; the group owner changes it | Admin | ✅ | ❌ |
| `/admincache` | reload the admin list | Admins | Admin | ✅ | ❌ |
| `/clearadmincache` | clear the cached admin list | Admins | Admin | ✅ | ❌ |
| `/setgtitle`, `/setgrouptitle` | change the group title | Admins with Change Group Info | Change Group Info | ✅ | ❌ |
| `/setgpic`, `/setgrouppic` | set the replied photo as the group picture | Admins with Change Group Info | Change Group Info | ❌ | ❌ |
| `/setgdesc`, `/setgroupdesc`, `/setdescription` | change the group description | Admins with Change Group Info | Change Group Info | ✅ | ❌ |
| `/timezone` | show or set the chat's timezone | Admins with Change Group Info | — | ✅ | ❌ |
| `/ephemeral` | show private answers only to the asker, in the group | Admins | Admin | ✅ | ❌ |

## [AISpam](/commands/aispam/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/aispam` | show or toggle the AI spam filter | Admins | — | ✅ | ✅ |

## [Antiflood](/commands/antiflood/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/flood` | show the antiflood settings | Everyone | Admin | ✅ | ✅ |
| `/setflood` | messages allowed (no gap over 60 s) before action (off to disable) | Admins | Admin | ✅ | ❌ |
| `/setfloodmode` | action on flooders: ban, kick, mute, or tban/tmute with a required duration (e.g. tmute 10m) | Admins | Admin | ✅ | ❌ |
| `/delflood`, `/clearflood` | delete flooded messages too | Admins | Admin | ✅ | ❌ |

## [AntiRaid](/commands/antiraid/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/antiraid` | show, enable or disable raid mode | Admins | Admin | ✅ | ✅ |
| `/raidtime` | set how long raid mode lasts | Admins | Admin | ✅ | ❌ |
| `/raidactiontime` | set the temp-ban length during a raid | Admins | Admin | ✅ | ❌ |
| `/autoantiraid` | auto-enable raid mode after N joins per minute | Admins | Admin | ✅ | ❌ |

## [Approvals](/commands/approvals/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/approve` | exempt a user from antiflood, antiraid, blacklists, locks, captcha and the AI spam filter | Admins | Admin | ✅ | ❌ |
| `/unapprove` | remove a user's approval | Admins | Admin | ✅ | ❌ |
| `/approval` | check whether a user is approved | Admins | Admin | ✅ | ❌ |
| `/approved` | list approved users | Admins | Admin | ✅ | ❌ |
| `/unapproveall` | remove all approvals (creator only) | Group owner | — | ✅ | ❌ |

## [Backup](/commands/backup/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/export` | export chat settings to a JSON file | Admins | Admin | ❌ | ❌ |
| `/import` | restore settings from a replied backup file | Group owner | Admin | ❌ | ❌ |
| `/reset` | reset settings to defaults | Group owner | Admin | ❌ | ❌ |

## [Bans](/commands/bans/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/ban` | ban a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/sban` | ban silently and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dban` | ban and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/tban` | ban for a time (m/h/d/w) | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unban` | unban a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/kick` | kick a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/skick` | kick silently and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dkick` | kick and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/kickme` | kick yourself | Everyone | Ban Users | ❌ | ✅ |
| `/banme` | ban yourself | Everyone | Ban Users | ❌ | ✅ |
| `/restrict` | pick kick, ban or mute from buttons | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unrestrict` | pick unmute or unban from buttons | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unbanall` | unban all known users (owner only) | Group owner | Ban Users | ✅ | ❌ |
| `/baninfo` | show a user's ban record | Admins with Ban Users | — | ✅ | ❌ |
| `/banlist` | list the open bans | Admins with Ban Users | — | ✅ | ❌ |

## [Blacklists](/commands/blacklists/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/blacklists`, `/blocklists` | list blacklisted words | Everyone | Admin | ✅ | ✅ |
| `/addblacklist`, `/blacklist`, `/addblocklist`, `/blocklist` | blacklist a word | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/rmblacklist`, `/rmblocklist`, `/unblacklist` | remove a word from the blacklist | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/blaction`, `/blacklistaction` | action on a blacklisted word: mute, kick, ban, warn, none, or tban/tmute with a required duration (e.g. tban 1d) | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/remallbl`, `/rmallbl`, `/rmblocklistall`, `/rmallblocklist` | remove all blacklisted words | Group owner | — | ✅ | ❌ |

## [Captcha](/commands/captcha/)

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

## [Connections](/commands/connections/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/connect` | manage a group from PM | Everyone | — | ❌ | ❌ |
| `/disconnect` | disconnect from the group | Everyone | — | ❌ | ❌ |
| `/reconnect` | reconnect to the last group | Everyone | — | ❌ | ❌ |
| `/connection` | show the connected group | Everyone | — | ❌ | ❌ |
| `/settings` | see a group's settings from PM | Admins | — | ❌ | ❌ |
| `/allowconnect` | allow members to connect to this group | Admins | — | ✅ | ❌ |

## [Dev](/commands/devs/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/adddev` | Grant developer permissions to a user. | Bot owner | — | ❌ | ❌ |
| `/addsudo` | Grant sudo permissions to a user. | Bot owner | — | ❌ | ❌ |
| `/chatinfo` | Display detailed information about a chat. | Bot owner and developers | — | ❌ | ❌ |
| `/chatlist` | Generate and send a list of all active chats. | Bot owner and developers | — | ❌ | ❌ |
| `/leavechat` | Force the bot to leave a specified chat. | Bot owner and developers | — | ❌ | ❌ |
| `/remdev` | Revoke developer permissions from a user. | Bot owner | — | ❌ | ❌ |
| `/remsudo` | Revoke sudo permissions from a user. | Bot owner | — | ❌ | ❌ |
| `/stats` | Display bot statistics and system info. | Bot owner and developers | — | ❌ | ❌ |
| `/teamusers` | List all team members. | Bot owner, developers and sudo users | — | ❌ | ❌ |

## [Digest](/commands/digest/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/digest` | show the weekly digest state, turn it on or off, choose its destination, or preview it | Admins | Admin | ❌ | ❌ |

## [Disabling](/commands/disabling/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/disable` | disable a command for members | Admins | Admin | ✅ | ❌ |
| `/enable` | re-enable a command | Admins | Admin | ✅ | ❌ |
| `/disableable` | list commands that can be disabled | Everyone | — | ❌ | ❌ |
| `/disabled` | list disabled commands | Everyone | Admin | ✅ | ✅ |
| `/disabledel` | delete disabled commands sent by members | Admins | Admin | ✅ | ❌ |

## [Federations](/commands/federations/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/newfed` | create a federation | Everyone | — | ❌ | ❌ |
| `/renamefed` | rename your federation | Everyone | — | ❌ | ❌ |
| `/delfed` | delete your federation | Federation owner | — | ❌ | ❌ |
| `/fedinfo` | show federation info | Everyone | — | ❌ | ✅ |
| `/fedadmins` | list federation admins | Everyone | — | ❌ | ✅ |
| `/fedpromote` | make a user a federation admin | Federation owner | — | ❌ | ❌ |
| `/feddemote` | remove a federation admin | Federation owner | — | ❌ | ❌ |
| `/feddemoteme` | step down as federation admin | Everyone | — | ❌ | ❌ |
| `/joinfed` | join this chat to a federation | Group owner | — | ❌ | ❌ |
| `/leavefed` | leave the federation | Group owner | — | ❌ | ❌ |
| `/chatfed` | show this chat's federation | Everyone | — | ❌ | ✅ |
| `/myfeds` | list your federations | Everyone | — | ❌ | ❌ |
| `/fban` | ban a user across the federation | Federation owner and admins | — | ❌ | ❌ |
| `/unfban`, `/funban` | lift a federation ban | Federation owner and admins | — | ❌ | ❌ |
| `/fedstat`, `/fbanstat` | check a user's federation bans | Everyone | — | ❌ | ✅ |
| `/fedreason` | require a reason for fbans | Federation owner | — | ❌ | ❌ |
| `/fednotif` | notify the owner of fbans in PM | Federation owner | — | ❌ | ❌ |
| `/quietfed` | hide passive fban notices in this chat | Admins | — | ❌ | ❌ |
| `/subfed` | subscribe to another federation's bans | Federation owner | — | ❌ | ❌ |
| `/unsubfed` | unsubscribe from a federation | Federation owner | — | ❌ | ❌ |
| `/fedsubs` | list subscribed federations | Federation owner | — | ❌ | ✅ |
| `/fbanlist` | export the fban list | Federation owner | — | ❌ | ❌ |
| `/importfbans` | import fbans from a replied file | Federation owner | — | ❌ | ❌ |
| `/setfedlog` | set the federation log chat | Federation owner | — | ❌ | ❌ |
| `/unsetfedlog` | remove the federation log chat | Federation owner | — | ❌ | ❌ |

## [Filters](/commands/filters/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/filter`, `/addfilter` | auto-reply to a trigger word | Admins with Change Group Info | — | ❌ | ❌ |
| `/filters` | list filters | Everyone | Admin | ✅ | ✅ |
| `/stop`, `/rmfilter`, `/removefilter` | remove a filter | Admins with Change Group Info | — | ❌ | ❌ |
| `/stopall` | remove all filters | Group owner | — | ✅ | ❌ |

## [Formatting](/commands/formatting/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/markdownhelp`, `/formatting` | show the formatting guide | Everyone | — | ❌ | ❌ |

## [Greetings](/commands/greetings/)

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

## [Help](/commands/help/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/about` | Show bot information, version, and useful links. | Everyone | — | ❌ | ❌ |
| `/commands` | Show the commands by section, only those you can use; in groups, sends a button to open the menu in PM. | Everyone | — | ❌ | ❌ |
| `/donate` | Show donation information for supporting the project. | Everyone | — | ❌ | ❌ |
| `/extend` | Send every command of every module in one list; in groups, sends a button to get it in PM. | Everyone | — | ❌ | ❌ |
| `/help` | Show help menu with module list; use /help &lt;module&gt; for details. | Everyone | — | ❌ | ❌ |
| `/start` | Show the welcome message with navigation menu. | Everyone | — | ❌ | ❌ |

## [Languages](/commands/languages/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/lang` | change the bot language for you or the group | Everyone | — | ❌ | ❌ |

## [Locks](/commands/locks/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/lock` | lock a message type | Admins | Admin | ✅ | ❌ |
| `/unlock` | unlock a message type | Admins | Admin | ✅ | ❌ |
| `/locks` | show current locks | Admins | Admin | ✅ | ✅ |
| `/locktypes` | list lockable types | Everyone | Admin | ✅ | ✅ |
| `/nightmode` | extra locks on a daily schedule | Admins | Admin | ✅ | ❌ |

## [LogChannels](/commands/logchannels/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/setlog` | set a log channel (send it in the channel) | Admins | — | ✅ | ❌ |
| `/unsetlog` | remove the log channel | Admins | — | ✅ | ❌ |
| `/logchannel` | show the log channel | Everyone | — | ✅ | ❌ |
| `/logcategories` | list log categories | Everyone | — | ❌ | ❌ |
| `/log` | enable a log category | Admins | — | ✅ | ❌ |
| `/nolog` | disable a log category | Admins | — | ✅ | ❌ |

## [Misc](/commands/misc/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/info` | show user info | Everyone | — | ❌ | ✅ |
| `/id` | show chat or user ID | Everyone | — | ❌ | ✅ |
| `/ping` | check the bot's response time | Everyone | — | ❌ | ✅ |
| `/stat` | count messages in the chat | Everyone | — | ❌ | ✅ |
| `/tell` | make the bot reply to a message with your text | Admins | — | ❌ | ❌ |
| `/tr` | translate a message | Everyone | — | ❌ | ✅ |
| `/removebotkeyboard` | remove a stuck bot keyboard | Everyone | — | ❌ | ❌ |
| `/stickerid` | get a sticker's file ID | Everyone | — | ❌ | ✅ |
| `/zombies` | kick deleted accounts | Admins | Ban Users | ❌ | ❌ |
| `/github` | look up a GitHub user or repo | Everyone | — | ❌ | ✅ |
| `/wiki` | search Wikipedia | Everyone | — | ❌ | ✅ |
| `/ud` | look up Urban Dictionary | Everyone | — | ❌ | ✅ |
| `/runs` | a random quip | Everyone | — | ❌ | ✅ |

## [Mutes](/commands/mutes/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/mute` | mute a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/smute` | mute silently and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dmute` | mute and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/tmute` | mute for a time (m/h/d/w) | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/unmute` | unmute a user | Admins with Ban Users | Ban Users | ✅ | ❌ |

## [Notes](/commands/notes/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/save`, `/addnote` | save a note | Admins with Change Group Info | Admin | ❌ | ❌ |
| `/get` | get a note (or #name) | Everyone | — | ❌ | ✅ |
| `/notes`, `/saved` | list notes | Everyone | Admin | ✅ | ✅ |
| `/clear`, `/rmnote` | delete a note | Admins with Change Group Info | Admin | ❌ | ❌ |
| `/clearall` | delete all notes (owner only) | Group owner | — | ✅ | ❌ |
| `/privnote`, `/privatenotes` | send notes in PM | Admins | — | ✅ | ❌ |

## [Pins](/commands/pins/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/pin` | pin the replied message | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/unpin` | unpin a message | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/unpinall` | unpin all messages | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/pinned` | show the pinned message | Everyone | Admin | ❌ | ❌ |
| `/permapin` | pin a custom message from the bot | Admins with Pin Messages | Pin Messages | ❌ | ❌ |
| `/antichannelpin` | stop auto-pins from the linked channel | Admins | Admin | ✅ | ❌ |
| `/cleanlinked` | delete linked channel posts | Admins | Admin | ✅ | ❌ |

## [Probation](/commands/probation/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/probation` | show or toggle new-member probation, or set its time, messages, length, blocked content and notice | Admins with Ban Users | Admin | ✅ | ❌ |

## [Purges](/commands/purges/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/del` | delete the replied message | Admins with Delete Messages | Delete Messages | ❌ | ❌ |
| `/purge` | delete everything from the replied message on | Admins with Delete Messages | Delete Messages | ❌ | ❌ |
| `/purgefrom` | mark where a range delete starts | Admins with Delete Messages | Delete Messages | ❌ | ❌ |
| `/purgeto` | delete up to the replied message | Admins with Delete Messages | Delete Messages | ❌ | ❌ |

## [Reactions](/commands/reactions/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/addreaction` | react to a keyword with an emoji | Admins with Change Group Info | — | ✅ | ❌ |
| `/removereaction` | remove a keyword reaction | Admins with Change Group Info | — | ✅ | ❌ |
| `/reactions` | list reactions | Everyone | — | ✅ | ❌ |
| `/resetreactions` | remove all reactions | Admins with Change Group Info | — | ✅ | ❌ |

## [Recurring](/commands/recurring/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/recurring` | add, list or remove messages the bot posts on a schedule | Admins with Change Group Info | — | ❌ | ❌ |

## [Reports](/commands/reports/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/report` | report the replied message to admins (or @admin) | Everyone | — | ❌ | ✅ |
| `/reports` | reports on or off, block or unblock reporters, auto-mute | Admins | Admin | ❌ | ❌ |

## [Rules](/commands/rules/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/rules` | show the rules | Everyone | Admin | ✅ | ✅ |
| `/setrules` | set the rules | Admins | Admin | ✅ | ❌ |
| `/resetrules`, `/clearrules` | reset the rules | Admins | Admin | ✅ | ❌ |
| `/privaterules` | send the rules in PM | Admins | Admin | ✅ | ❌ |
| `/rulesbtn`, `/rulesbutton` | set the rules button text | Admins | Admin | ✅ | ❌ |
| `/resetrulesbutton`, `/clearrulesbutton`, `/clearrulesbtn`, `/resetrulesbtn` | reset the rules button text | Admins | Admin | ✅ | ❌ |

## [SpamDB](/commands/spamdb/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/spamdb` | show or toggle the spam database join check, choose its databases, or set its action | Admins | — | ✅ | ✅ |

## [SpamFilter](/commands/spamfilter/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/spam` | delete the replied spam, ban its sender and save it as a sample | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/spamfilter` | show or switch the spam filter, or set its threshold | Admins | Admin | ❌ | ❌ |
| `/spamsamples` | list the chat's spam samples | Admins | Admin | ❌ | ❌ |
| `/forgetspam` | delete a spam sample | Admins | Admin | ❌ | ❌ |

## [Warns](/commands/warns/)

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/warn` | warn a user | Admins with Ban Users | Ban Users | ✅ | ❌ |
| `/swarn` | warn and delete your command | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ✅ | ❌ |
| `/dwarn` | warn and delete the replied message | Admins with Ban Users and Delete Messages | Ban Users, Delete Messages | ❌ | ❌ |
| `/warns` | show a user's warnings | Everyone | — | ✅ | ✅ |
| `/rmwarn`, `/unwarn` | remove a user's last warning | Admins | Admin | ✅ | ❌ |
| `/resetwarns`, `/resetwarn` | reset a user's warnings | Admins | Admin | ✅ | ❌ |
| `/resetallwarns` | reset all warnings in the chat | Group owner | — | ✅ | ❌ |
| `/warnings` | show warn settings | Admins | Admin | ✅ | ❌ |
| `/setwarnlimit` | warnings before punishment | Admins | Admin | ✅ | ❌ |
| `/setwarntime` | how long a warn counts | Admins | Admin | ✅ | ❌ |
| `/setwarnmode` | punishment: ban, kick, mute, tban or tmute | Admins | Admin | ✅ | ❌ |

<!-- /generated:commands -->

## Command Registration System

### Legacy Registration

Every module registers with `RegisterLegacyModule` in its `init()` function. Loading a module marks it enabled in `/help` automatically; watcher-only modules pass `RegisterLegacyModuleOptions{NoHelp: true}`. Help registers at `PriorityFinal` and loads last inside `LoadAllModules`:

```go
func init() {
    RegisterLegacyModule("Bans", 70, LoadBans)
}
```

### Declarative Command Pipeline

Every user command uses `WrapCommand` with a `CommandDescriptor`:

```go
helpers.WrapCommand(dispatcher, helpers.CommandDescriptor{
    Name:  "pin",
    Group: pinsModule.handlerGroup, // 10
    RequiredChecks: []helpers.CheckFunc{
        helpers.RequireGroup(),
        helpers.RequireUserAdmin(),
        helpers.RequireBotAdmin(),
        helpers.CanUserPin(),
        helpers.CanBotPin(),
    },
}, pinsModule.pin)
```

`/permapin` is registered as its own descriptor with the same checks. Set `Aliases` and `Disableable: true` on a descriptor only when the command has aliases or chats may disable it.

**Key types** (from `alita/utils/helpers/command_pipeline.go`):

| Type | Description |
|------|-------------|
| `CommandDescriptor` | Declarative command configuration (Name, Aliases, Group, RequiredChecks, Disableable, PMGroupArg) |
| `CommandContext` | Context passed through the command pipeline |
| `CheckFunc` | Permission check function signature |
| `WrapCommand` | Main pipeline builder with automatic check execution |

A `CheckFunc` returns `false` to stop the command and handles any refusal reply or anonymous-admin confirmation prompt itself. Bot-team checks intentionally refuse silently. Handlers must not add another refusal reply. Descriptors with `RequiredChecks` require an identifiable user; unchecked commands may receive a nil `CommandContext.User`.

`Disableable: true` makes `WrapCommand` both register the command and every alias for `/disable` and enforce the setting for all of those spellings. Disabling any spelling silences them all for non-admins. The wrapper checks before `RequiredChecks` and again when a check resolves another target group, so the group's setting also applies to queries from PM. Group admins remain exempt. With `/disabledel` enabled, disabled command messages sent in the group are deleted; PM messages are never deleted.

**Pre-built CheckFunc builders**:

| Function | Description |
|----------|-------------|
| `RequireGroup()` | Ensures command is used in a group |
| `RequireBotAdmin()` | Ensures bot is admin |
| `RequireUserAdmin()` | Ensures user is admin |
| `RequireConnectedAdmin(requirement)` | Resolves the current group or PM's named/connected group and requires the user to be its admin; `requirement` controls whether the bot must also be admin |
| `RequireConnectedMember(requirement)` | Resolves the same target for member-readable commands; `requirement` controls whether the bot must be admin |
| `RequireBotOwner()` | Silently accepts only the configured bot owner |
| `RequireBotDeveloper()` | Silently accepts the bot owner and developers, but not sudo users |
| `RequireBotTeamMember()` | Silently accepts the bot owner, developers and sudo users |
| `RequireIdentifiedUser()` | Requires an identifiable user without requiring a role |
| `CanUserPromote()` | Checks user can promote members |
| `CanBotPromote()` | Checks bot can promote members |
| `CanUserPin()` | Checks user can pin messages |
| `CanBotPin()` | Checks bot can pin messages |
| `CanInvite()` | Checks the bot and user can manage invite links |
| `CanUserChangeInfo()` | Checks user can change chat info |
| `CanBotChangeInfo()` | Checks bot can change chat info |
| `CanUserRestrict()` | Checks user can restrict members |
| `CanBotRestrict()` | Checks bot can restrict members |
| `RequireUserOwner()` | Ensures user is the chat owner |
| `CanUserDelete()` | Checks user can delete messages |
| `CanBotDelete()` | Checks bot can delete messages |

The connected checks take a `helpers.BotAdminRequirement`: pass `helpers.BotAdminRequired` or `helpers.BotAdminNotRequired`, not a boolean.

The connected checks update both `CommandContext.Chat` and `ctx.EffectiveChat`, so later checks and the handler act on the resolved group while replies stay in the original chat. Named PM groups win over the saved connection; `PMGroupArg` still owns parsing and the no-fallback rule for commands without their own arguments. Connection refusals keep their existing bot-before-user order. These checks do not themselves request anonymous proof; a following `CanUser*` check does so when required.

Declare unconditional checks in `CommandDescriptor.RequiredChecks`. For checks that depend on parsed arguments, call `helpers.RunChecks(c, checks)` at the relevant handler branch; it runs checks in order and stops at the first refusal.

`helpers.RunCommand(b, ctx, name)` invokes the registered pipeline as the effective actor for both anonymous-admin proof replay and watcher-triggered commands. It does not re-enter watcher groups or rewrite the message.

