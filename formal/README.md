# Formal models and proofs

This directory holds machine-checked models of the parts of Alita where concurrency or Telegram's
semantics made bugs hard to see in review. It covers three areas: the captcha member hold, how joins
and leaves are classified, and the antiflood reset. Each model names the Go code it describes. That
correspondence is kept by hand, so read "What is not proven" before relying on a result.

## Running the checks

| What | Command | Where it runs |
| --- | --- | --- |
| TLA+ models (TLC 1.7.4) | `make check-formal` (`scripts/check_formal.sh`, Docker) | CI job `Formal Models` |
| Lean proofs (Lean 4 v4.34.0) | `cd formal/<area>/lean && lake build` | locally only |

`scripts/check_formal.sh` runs every entry of its `MODELS` list. It expects each model either to
pass or to violate one named invariant. A model of buggy code that stops failing means the spec no
longer describes the bug, so that counts as a failure too. Add every new config to `MODELS`.

## What is checked

| Area | Tool | Files | Result |
| --- | --- | --- | --- |
| Captcha member hold | TLA+ / TLC | `captcha/MemberHold.tla`, `captcha/*.cfg` | The fixed code satisfies 5 invariants (2.0M and 2.2M distinct states). The old code and each config with one fix removed violate the invariant that fix guards. |
| Join/leave classification | Lean 4 | `membership/lean/Membership.lean` | 8 theorems, no `sorry` |
| Antiflood idle reset | TLA+ / TLC and Lean 4 | `antiflood/` | The fixed code satisfies progress; the old code livelocks |

## Captcha member hold (`captcha/MemberHold.tla`)

This model covers one member in one chat across two memberships (join, leave, join, leave). Its
steps are:

- `SendCaptcha`: check membership, create the attempt, mute, then arm the prompt or roll back.
- The leave handler.
- The deadline (timer or sweep) and `failCaptchaMember` with a kick or a 24-hour mute.
- A right answer.
- The unmute worker.

Every Go step that reads or writes Telegram or the database is its own TLA+ action, so TLC tries
every interleaving of concurrently handled updates.

### Invariants

| Invariant | Meaning |
| --- | --- |
| `GoneGetsNothing` | A failure action never hits someone who already left. |
| `NoStuckMute` | While a captcha mute is in force, something remains that will lift it: a pending attempt or a scheduled unmute. Otherwise the member stays muted for good, even after they rejoin. |
| `NoBypass` | Once the handlers settle, a member in the chat with a pending challenge is muted. |
| `LeaveSettlesOwn` | A leave never ends the challenge of a later membership. |
| `TypeOK` | Type correctness. |

### Bugs found and fixed

Each row was found as a TLC counterexample (the last one by the Lean proof), then fixed in Go. Each
Go test listed fails with its fix reverted.

| Bug (old behaviour) | Fixed behaviour | Config that shows it | Go test |
| --- | --- | --- | --- |
| Updates run concurrently, so a leave handled after the rejoin's join ended the new challenge, and the member got in unsolved. | `endCaptchaOnLeave` ends only an attempt created before the leave's date. | `MemberHoldBuggy`, `MemberHoldNoLeaveFence` → `LeaveSettlesOwn` | `TestStaleLeaveDoesNotEndTheRejoinsChallenge` |
| A leave deleted the member's scheduled unmutes and lifted nothing, on the theory that a member who left has nothing to unmute. Telegram keeps a restriction across a leave, so the member stayed muted after rejoining. | A leave releases the challenge and lifts its mute. A ban still deletes the schedule, because lifting could undo it. | `MemberHoldNoLeaveRelease` → `NoStuckMute` | `TestLeaveEndsAPendingCaptchaAndRejoinStartsAFreshOne`, `TestHeldMemberLeavingEndsTheChallenge` |
| `SendCaptcha`'s mute could land after a leave had already claimed and lifted the attempt. The rollback then failed to claim and left that mute in place. | `rollBackMutedCaptcha` lifts the mute when it could not claim, unless a hold is still owed. | `MemberHoldNoMemberLock` → `NoStuckMute` | `TestCaptchaMuteThatLandsAfterTheLeaveIsLifted` |
| The unmute worker's lift, decided before a newer mute, could land after it. Its separate re-mute could also race a newer lift. | `liftCaptchaMute` decides and unmutes under a per-member advisory lock (`captcha.WithMemberLock`), and only when no hold is owed (`HoldOwed`). Attempt creation and the 24-hour mute take the same lock. | `MemberHoldNoMemberLock` → `NoStuckMute` | `TestUnmuteWorkerKeepsTheMuteOfAPendingChallenge`, `TestCaptchaAttemptCreationWaitsForTheMemberLock` (Postgres) |
| The 24-hour failure mute wrote its row and restricted the member as two separate steps, so a lift could fall between them. | Both happen under the member lock. A failed mute falls back to the claim's immediate unmute. | `MemberHoldNoMemberLock` | none of its own; model only |
| A member who left while held is reported `restricted` with `is_member` false, not `left`. The failure action applied to them anyway: a kick, or a 24-hour mute, of someone no longer in the chat. | `failCaptchaMember` treats them as gone and lifts the captcha mute. | `MemberHoldBuggyGone`, `MemberHoldNoGoneCheck` → `GoneGetsNothing` | `TestCaptchaFailureLiftsTheMuteOfAMemberWhoLeftHeld` |
| `ExtractJoinLeftStatusChange` returned "no change" whenever the status string was unchanged. It therefore dropped a held member's leave and rejoin (`restricted` → `restricted`, with `is_member` flipping). | Membership is `chat_status.IsMember`, compared before and after. | Lean: `held_leave`, `held_rejoin` | the restricted cases of `TestExtractJoinLeftStatusChange`, `TestHeldMemberLeavingEndsTheChallenge` |

`MemberHoldFixedKick` and `MemberHoldFixedMute` have every fix on, one for each failure action. Each
`MemberHoldNo*` config turns off one fix and must violate the invariant listed in `check_formal.sh`,
which shows that fix is needed.

Two fixes do not show up in the model. Turning off `ClassifierFixed` or `CreateClearsRows` still
passes, because the other fixes cover the invariants. They stay in the code for reasons the model
does not capture:

- The classifier fix is the `is_member` semantics that the Bot API documents and the Lean proof
  checks. Other leave work also depends on seeing the leave: clearing the join claim and ending
  probation.
- A new challenge clears older scheduled unmutes, so passing it lets the member in, as before.
  Otherwise a 24-hour mute from an earlier membership would count as a hold still owed and outlast
  the pass.

## Join/leave classification (`membership/lean`)

The proofs model `chat_status.IsMember` and `ExtractJoinLeftStatusChange` as Lean functions:

- `join_iff`, `leave_iff`: a join is exactly a non-member becoming a member, and a leave is exactly
  the reverse.
- `not_join_and_leave`: no update is both a join and a leave.
- `fix_agrees_on_status_change`: when the status changes, the fixed classifier answers as the old
  one did.
- `same_status_join_or_leave`: with an unchanged status, the fix reports a join or leave only for a
  restricted user whose `is_member` flipped.
- `held_leave`, `held_rejoin`: the old classifier drops those transitions and the fixed one sees
  them.
- `restriction_change_is_no_event`: restricting someone who stays in the chat is neither a join nor
  a leave.

## Antiflood idle reset (`antiflood/`)

`FloodReset.tla` models `updateFloodWithSettings`'s commit loop on its `sync.Map` slot. The old code
treated a slot that was idle but still present as absent. Its `LoadOrStore` then never committed,
and the loop retried forever (`FloodResetBuggy` violates `ProgressInv`). The Lean file proves the
same step functions: the old code does not commit, the fixed code resets an idle slot, and the
stored count never exceeds the limit.

## Assumptions

- **Telegram semantics.** These come from the Bot API documentation and are not tested against the
  live API:
  - A restricted user who leaves stays `restricted` with `is_member` false.
  - A restriction survives a rejoin.
  - A kick (`unbanChatMember` without `only_if_banned`) removes the member along with their
    restrictions.
  - Updates for one chat can be handled in any order.
- **The leave fence uses the update's `date`, which has one-second resolution.** A challenge created
  in the same second as the leave is not ended by the leave. Its deadline ends it instead, and the
  deadline sees the member gone.
- **24 hours do not pass between `executeCaptchaFailureAction` writing the 24-hour row and its
  restrict.** This is the `HoldDue` precondition.
- **The member lock exists only on PostgreSQL.** SQLite gets mutual exclusion from its single
  writer, and the test suite uses a single connection. A database call inside a locked section that
  bypassed the `MemberLock` would deadlock there, so the SQLite suite also guards against that
  mistake.
- **Claims are compare-and-delete operations by attempt id**, as the repository's `*Atomic`
  functions implement them.

## What is not proven

- **Code-to-model correspondence.** The models are hand-written abstractions of the Go code. Nothing
  checks that the Go code still matches them. The Go tests listed above guard the individual fixes,
  not the whole model.
- **Bounds.** The captcha model checks one member in one chat, at most two memberships (`K = 2`),
  and one instance each of the deadline, pass and worker handlers at a time. In the real bot, the
  timer and the sweep can run together; their compare-and-delete claims let only one win, but the
  model does not interleave two of them. Refreshes, multi-round challenges, join-request captchas,
  bans and approvals are not modelled.
- **Safety only.** No fairness or liveness is checked. `NoStuckMute` says something remains that
  would lift a mute. It does not say the lift eventually happens: that relies on the unmute worker
  running and Telegram eventually accepting the call.
- **Everything else is unverified.** That includes the rest of the bot, such as locks, warns,
  federations, connections, backups, the opstate claims and the migration runner.

## Found and not fixed

These are open questions for the maintainers. The captcha one is model-checked; the rest come from
code review during this work and were not reproduced by a model or a test.

- **The captcha can lift an admin's mute.** Suppose an admin mutes a member who has no captcha
  running. The member leaves and rejoins. Telegram keeps the mute, but the new challenge's pass lifts
  it. `MemberHoldAdminMute` shows the trace (`AdminMuteKept`). This behaviour predates this work:
  before it, the rejoin reached `SendCaptcha` through the `new_chat_members` service message whenever Telegram posted one. Two
  obvious fixes both change behaviour a chat can see:
  - Skip the challenge for a joiner who is already restricted. This opens a captcha bypass once a
    timed mute expires.
  - Restore the joiner's earlier permissions on a pass, rather than the chat defaults.

  This needs a product decision.
- **Shutdown, review findings:**
  - Stopping the jobs is bounded on purpose (#1344): `jobs.StopContext` returns after the 10 s
    handler limit, and the phase barrier moves on. A tick that ignores its cancelled context keeps
    running and can write after `PhaseDatabase` has closed the database. The `captchaUnmute` job is
    one such tick: it drops its context and lifts every due row.
  - `httpserver.Server.Stop` likewise stops waiting for webhook dispatches after 10 s.
  - `ratelimit.SendLimiter.Wait` is not capped by `MaxSendRetryAfter` when a pause begins
    mid-wait.
- **opstate (`alita/utils/opstate`), review findings:**
  - The local claim and payload maps are never swept.
  - Clearing a join claim on leave lets a late duplicate of the join update be processed again
    (a second welcome or join count).
  - Once Redis recovers, the mirror overwrites `ClaimLocal`'s entries, so duplicates are no longer
    excluded.
  - It relies on Redis 6.2+ commands (`GETDEL`, `ZRANGE ... REV`).
- **Migrations, review findings:**
  - The advisory lock does not hold behind PgBouncer in transaction-pooling mode.
  - `scripts/migrate_psql.sh` checks whether a migration is applied before it takes the lock, so a
    concurrent runner fails on the duplicate version rather than skipping.
  - Setting `MIGRATIONS_DIR` breaks the checksum parity between the script and the bot.
  - A relative `./migrations` path fails `filepath.Glob`'s prefix check.
