# AGENTS.md

Alita Robot: Telegram group-management bot. Go module `github.com/divkix/Alita_Robot`; PostgreSQL (GORM) + Redis.

This file holds only judgment that no check can catch. Lints (`.golangci.yml`), tests (`internal/conventions`,
`internal/agentsmd`, package tests) and CI enforce the mechanical rules, and their failure messages say what to do.
A rule about one package lives in that package's doc comments: read the doc comments of the files you touch.

## Commands

```bash
make test                 # the only valid full run: tags, race, skip gate
make lint                 # golangci-lint; CI also gates new code on dupl/gocyclo
make nilaway              # nil-panic analysis; no suppression comments exist, so make the nil flow explicit
make check-translations   # locale keys the code uses but a locale lacks, and values copied from en.yml
make generate-docs        # after changing a command descriptor, en.yml *_extend_msg, config.yml examples/alt_names, or lock types
make bump-version TAG=vX.Y.Z   # the only way to change version strings
go test -tags testtools -race -count=1 -run '^TestName$' ./alita/db/warns   # one test
```

Pass `-tags testtools` to every `go test`: without it, tagged test files and helpers drop out silently.

## Product

- Additive by default: a new feature leaves what existing commands, settings and defaults do unchanged.
- New behaviour a chat can see (spam checks, captcha, auto-actions) ships off and is enabled per chat.
- Change an existing default or command meaning only to fix a bug; commit it as `fix:` with the old and new
  behaviour in the body.
- Group-only and connection-based usage keep working when a PM or shortcut form is added.
- In PM a group the user names wins over the connected group, and a command that cannot tell which group is meant
  refuses instead of falling back to the connection (`resolvePMGroupArg`): acting in the wrong group is worse than
  a refusal that costs one retry.
- A PM reply about a group names it: end the text with `withGroupLine`.
- Approved users skip every automatic check (antiflood, antiraid, aispam, spam filter, locks, blacklists, captcha,
  probation, report auto-mute); a new one skips them too.

## Handlers

- Handler groups run in order: `-10` captcha sweeper · `-6` fed-ban watcher (ordinary messages) · `-2` admin-cache ·
  `-1` users tracker + bot-joined · `0` commands/help + membership intake (`membershipHandlerGroup`: joins, leaves) ·
  `1` connected-chat guard · `2` probation · `3` aispam · `4` antiflood · `5`/`6` locks · `7` blacklists ·
  `8` reports+reactions · `9` filters · `10` pins · `11` log-channel.
- gotgbot stops a group at its first matching handler: watchers return `ext.ContinueGroups`, commands
  `ext.EndGroups`. A group-0 watcher returning `nil` silently kills every later group-0 handler.
- A command declares its aliases, ordered rights checks, PM group argument and `Disableable` in its
  `CommandDescriptor`; the handler does domain work, not a rights preamble. Argument-dependent checks run through
  `helpers.RunChecks` at the argument branch.
- A join guard is a stage of membership intake: add a `JoinStage` in `membershipDepsForJoin`, which takes the join
  both ways Telegram sends it. Only the intake touches the join claim (`claimJoin`); a stage just answers.

## Permissions and replies

- `chat_status` predicates return bools and send nothing; refuse through `PermissionResponder`. These reply
  themselves, so keep them out of watchers: `CanUser*` and `CanInviteAnswered` (the anonymous-admin proof keyboard),
  `IsUserConnected`, `UserHasPermissionForUpdate`.
- After a PM command swaps `ctx.EffectiveChat` to a group, replies still go to the chat the update came from, in its
  language (`lang.GetLanguage(ctx)`). Read the group's own language with
  `lang.GetLanguage(&ext.Context{EffectiveChat: group})`.
- `IsUserAdmin` returns false for channel and non-positive IDs: pass a user ID, never a chat ID.
- `*ForUpdate` predicates are memoised per update: call them before any state change in the same update.

## Data

- Repositories live in `alita/db/<domain>/`. Reads go through `cache.GetFromCacheOrLoad` with `cache.CacheKey` keys;
  every write calls `cache.DeleteCache` on each key it affects. The loader is `alita/db/cache`, not
  `alita/utils/cache`.
- Operational Redis keys stay outside the `alita:cache:` prefix, which `CLEAR_CACHE_ON_STARTUP` wipes.
- `UpdateRecord` skips zero values; write `false`/`0`/`""` with `UpdateRecordWithZeroValues`. Both return
  `gorm.ErrRecordNotFound` when no row matched.
- Check `TableName()` before raw SQL: several model names differ from their tables.
- Return every DB error on a state-changing path.
- A stored chat setting offered on two surfaces is declared in `alita/settings`; surfaces only parse and render.
- `migrations/*.sql` is the schema. `alita/db/migrations/runner.go` and `scripts/migrate_psql.sh` both apply
  migrations: change them together.

## Runtime traps

- `alita/db`'s `init()` connects to Postgres before `main()`. Keep DB access out of any `init()` that can run before
  it, and guard new pre-`main` side effects with `isCliModeActive`.
- Entity offsets are UTF-16: slice with `extraction.ExtractEntityText`, and match both `Entities` and
  `CaptionEntities`.
- Callback data has a 64-byte cap and `encodeCallbackData` returns `""` on overflow, which ships a dead button: keep
  user text in Redis behind a short token.
- A send no update caused (e.g. a scheduled post) waits for `ratelimit.GlobalSendLimiter().Do`.
- Register every new secret with `logredact.RegisterSecret` (6+ chars), or it is logged verbatim.
- Bot API, GORM and Redis calls get spans only on the update context: pass `tracing.UpdateContext(ctx)`. Spans carry
  no message text, SQL, bound values, Redis arguments or Bot API URL (it holds the token).
- `.env` in cwd auto-loads without overriding real env: run `--version` smoke checks from `/tmp`.

## Testing

- Postgres tests run only when both `DATABASE_URL` and `ALITA_TEST_DATABASE=true` are set, else SQLite; a stale shell
  export of either re-targets the suite.
- Assert observable behaviour (reply sent, row persisted, cache invalidated, gate enforced), not literals, source
  substrings or test-double internals.
- Handler tests act as `newAdminChatFixture`'s admin. 777000 and 1087968824 skip the admin cache; use them only to
  test those IDs.

## Releases and commits

- Release: `make bump-version` on a PR branch, merge, then tag `vX.Y.Z[-pre]`. `release.yml` waits for `ci.yml` on
  the tagged commit, so a new release gate goes in `ci.yml`.
- Keep dependencies on the latest versions that pass CI; document any pin with its reason and recheck trigger.
- Conventional Commits. The changelog drops `docs:`/`test:`/`chore:`/`ci:`/`deps:`, so a user-visible change needs
  `feat:` or `fix:`.
