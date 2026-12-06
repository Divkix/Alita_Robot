---
title: Notes Commands
description: Complete guide to Notes module commands and features
---

# 📝 Notes Commands

Save data for future users with notes!
Notes are great to save random tidbits of information; a phone number, a nice gif, a funny picture - anything!
*User commands:*
- /get <notename>: Get a note.
- #notename: Same as /get.
- /notes: List all notes in the current chat.
- /saved: Same as /notes.
Admin commands:
- /save /addnote <notename> <note text>: Save a new note called "word". Replying to a message will save that message. Even works on media!
- /clear /rmnote <notename>: Delete the associated note.
- /clearall: Delete ALL notes in a chat (chat owner only). This cannot be undone.
- /privatenotes /privnote <on/off>: Whether or not to send notes in PM. Will send a message with a button which users can click to get the note in PM. Without an argument, shows the current setting.

**Features:**
- **Text &amp; Media Support**: Save text messages, photos, videos, documents, and more
- **Custom Buttons**: Add inline keyboard buttons to notes
- **Formatting Options**: Control note visibility and behavior
- **Admin-Only Notes**: Restrict certain notes to administrators only
- **Private Notes**: Send notes privately to users via DM
- **Web Preview Control**: Link previews are off by default; add `{preview}` to turn them on
- **Protected Content**: Prevent note content from being forwarded

**Note Formatting Options:**
When saving a note, you can use special tags to control its behavior:
- `{private}` - Note will only be sent via DM, never in group
- `{noprivate}` - When fetched in a group, the note is sent in the group even if private notes are on (fetching it from PM still delivers it in PM)
- `{admin}` - Note can only be accessed by admins
- `{protect}` - Content cannot be forwarded
- `{nonotif}` - Send without notification sound
- `{preview}` - Show link previews (they are off by default)

**Private Notes Mode:**
When private notes are enabled (`/privatenotes on`), all notes are sent to users via DM instead of in the group. This keeps the group chat clean.

Individual notes can override this behavior:
- `{private}` - Always send privately
- `{noprivate}` - Always send in group

**Raw Note (No Formatting):**
Admins can see a note's raw content without formatting (for editing):
`/get notename noformat` or `#notename noformat`

**Notes of a group from PM:**
In PM, `/notes` and `/saved` take the group as the first argument: its ID, its @username, or the title of a group where you are an admin (case does not matter; quote a title with spaces):
`/notes -1001234567890`
`/notes @mygroup`
`/notes "My Group"`

This works without `/connect` and, when you are connected, lists the named group's notes instead of the connected one's; the connection stays as it is. The group passes the same checks as `/connect`. A title is looked up only among the connected group and the 50 most recently active groups where you have written; name any other group by its @username or ID. When two of your groups share a title, the bot lists both with their IDs and asks for the @username or ID. Without an argument and without a connection, the bot answers with the command's help, an example and the groups where you are an admin. In a group the argument is ignored.

<!-- generated:commands Notes (make generate-docs writes this block) -->

## Commands

| Command | What it does | Who can use it | Bot needs | Group in PM | Disableable |
|---|---|---|---|---|---|
| `/save`, `/addnote` | save a note | Admins with Change Group Info | Admin | ❌ | ❌ |
| `/get` | get a note (or #name) | Everyone | — | ❌ | ✅ |
| `/notes`, `/saved` | list notes | Everyone | Admin | ✅ | ✅ |
| `/clear`, `/rmnote` | delete a note | Admins with Change Group Info | Admin | ❌ | ❌ |
| `/clearall` | delete all notes (owner only) | Group owner | — | ✅ | ❌ |
| `/privnote`, `/privatenotes` | send notes in PM | Admins | — | ✅ | ❌ |

**Group in PM**: in a private chat with the bot, the command takes the group as its first argument. **Disableable**: admins can turn the command off for members with `/disable`.

### Examples

```text
/notes "My Group"
/saved "My Group"
/clearall "My Group"
/privnote @mygroup on
```

`/help` also finds this module as: `note`, `notes`.

<!-- /generated:commands -->

## Required Permissions

- Notes marked admin-only are shown only to admins.
- `#notename` works like `/get`, without the bot being an admin.

Anonymous admins receive only a confirmation button for `/save` and `/clear`,
including their aliases. Confirmation uses the tapping admin's rights and
preserves the original replied-to message or media.

`/disable saved` is accepted just like `/disable notes`. Disabling either
spelling silences both names for members; admins can still use them.
