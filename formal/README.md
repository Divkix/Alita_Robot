# Formal models and proofs

This directory holds machine-checked models of the parts of Alita where concurrency or Telegram's
semantics made bugs hard to see in review. It covers three areas: the captcha member hold, how joins
and leaves are classified, and the antiflood reset. Each model names the Go code it describes. That
correspondence is kept by hand, so read "What is not proven" before relying on a result.

## Running the checks

| What | Command | Where it runs |
| --- | --- | --- |
| TLA+ models (TLC 1.7.4) | `make check-formal` (`scripts/check_formal.sh`, Docker) | CI job `Formal Models` |
| Heavy TLA+ models | `FORMAL_HEAVY=1 scripts/check_formal.sh` (minutes, on every core) | locally only |
| Lean proofs (Lean 4 v4.34.0) | `cd formal/<area>/lean && lake build` | locally only |

`scripts/check_formal.sh` runs every entry of its `MODELS` list. It expects each model either to
pass or to violate one named invariant. A model of buggy code that stops failing means the spec no
longer describes the bug, so that counts as a failure too. Add every new config to `MODELS`, or to
`HEAVY_MODELS` when it is too large for CI.

## What is checked

| Area | Tool | Files | Result |
| --- | --- | --- | --- |
| Captcha member hold | TLA+ / TLC | `captcha/MemberHold.tla`, `captcha/*.cfg` | The fixed code satisfies 7 invariants (1.1M and 1.5M distinct states), also with two replicas challenging one join (41k and 55k states in CI; for the rejoin, 34.3M and 51.3M states, heavy). The old code, and each config with one fix removed, violate the invariant that fix guards. |
| Join/leave classification | Lean 4 | `membership/lean/Membership.lean` | 8 theorems, no `sorry` |
| Antiflood idle reset | TLA+ / TLC and Lean 4 | `antiflood/` | The fixed code satisfies progress; the old code livelocks |

## Captcha member hold (`captcha/MemberHold.tla`)

This model covers one member in one chat across two memberships (join, leave, join, leave). Its
steps are:

- `SendCaptcha`: check membership, create the attempt, mute, then arm the prompt or roll back.
  `Copies = 2` runs it twice for the last join, as two replicas do when each claims the join during
  a Redis outage.
- The leave handler.
- The deadline (timer or sweep) and `failCaptchaMember` with a kick or a 24-hour mute.
- A right answer.
- The unmute worker.
- An admin who mutes the member while no challenge runs: the restriction the captcha must not lift.

Every Go step that reads or writes Telegram or the database is its own TLA+ action, so TLC tries
every interleaving of concurrently handled updates.

### Invariants

| Invariant | Meaning |
| --- | --- |
| `GoneGetsNothing` | A failure action never hits someone who already left. |
| `NoStuckMute` | While a captcha mute is in force, something remains that will lift it: a pending attempt or a scheduled unmute. Otherwise the member stays muted for good, even after they rejoin. |
| `NoBypass` | Once the handlers settle, a member in the chat with a pending challenge is muted. |
| `LeaveSettlesOwn` | A leave never ends the challenge of a later membership. |
| `AdminMuteKept` | An admin's mute stays in force through every captcha step, including a leave, a rejoin and a pass; only a kick (the failure action) ends it. |
| `KeptIsAdmins` | The restriction a challenge keeps to restore is never the captcha's own mute, which would otherwise come back for good. |
| `TypeOK` | Type correctness. |

### Bugs found and fixed

Each row was found as a TLC counterexample (the last one by the Lean proof), then fixed in Go. Each
Go test listed fails with its fix reverted.

| Bug (old behaviour) | Fixed behaviour | Config that shows it | Go test |
| --- | --- | --- | --- |
| Updates run concurrently, so a leave handled after the rejoin's join ended the new challenge, and the member got in unsolved. | `endCaptchaOnLeave` ends only an attempt created before the leave's date. | `MemberHoldBuggy`, `MemberHoldNoLeaveFence` → `LeaveSettlesOwn` | `TestStaleLeaveDoesNotEndTheRejoinsChallenge` |
| A leave deleted the member's scheduled unmutes and lifted nothing, on the theory that a member who left has nothing to unmute. Telegram keeps a restriction across a leave, so the member stayed muted after rejoining. | A leave releases the challenge and lifts its mute. A ban still deletes the schedule, because lifting could undo it. | `MemberHoldNoLeaveRelease` → `NoStuckMute` | `TestLeaveEndsAPendingCaptchaAndRejoinStartsAFreshOne`, `TestHeldMemberLeavingEndsTheChallenge` |
| `SendCaptcha`'s mute could land after a leave had already claimed and lifted the attempt. The rollback then failed to claim and left that mute in place. | `muteForCaptcha` mutes under the member lock, and only while the attempt is pending; the claimer's lift then lands after it. | `MemberHoldNoMuteNeedsAttempt` → `NoStuckMute` | `TestCaptchaMuteForAnEndedChallengeIsNotApplied` |
| The unmute worker's lift, decided before a newer mute, could land after it. Its separate re-mute could also race a newer lift. | `liftCaptchaMute` decides and unmutes under a per-member advisory lock (`captcha.WithMemberLock`), and only when no hold is owed (`HoldOwed`). Attempt creation, the challenge's mute and the 24-hour mute take the same lock. | `MemberHoldNoMemberLock` → `NoBypass` | `TestUnmuteWorkerKeepsTheMuteOfAPendingChallenge`, `TestCaptchaAttemptCreationWaitsForTheMemberLock` (Postgres) |
| The 24-hour failure mute wrote its row and restricted the member as two separate steps, so a lift could fall between them. | Both happen under the member lock. A failed mute falls back to the claim's immediate unmute. | `MemberHoldNoMemberLock` | none of its own; model only |
| A member who left while held is reported `restricted` with `is_member` false, not `left`. The failure action applied to them anyway: a kick, or a 24-hour mute, of someone no longer in the chat. | `failCaptchaMember` treats them as gone and lifts the captcha mute. | `MemberHoldBuggyGone`, `MemberHoldNoGoneCheck` → `GoneGetsNothing` | `TestCaptchaFailureLiftsTheMuteOfAMemberWhoLeftHeld` |
| An admin mutes a member, who leaves and rejoins. Telegram keeps the mute, but passing the new challenge restored the chat's default permissions and so lifted it. | A challenge that starts with no captcha hold (no attempt, no scheduled unmute) keeps the member's restriction, read again under the lock, in `captcha_kept_restrictions`. Its ending restores it with its `until_date` instead of the defaults. | `MemberHoldNoKeepRestriction` → `AdminMuteKept` | `TestCaptchaPassRestoresTheRestrictionTheJoinerHad` |
| Found while fixing the row above. A late captcha lift (a leave's, the worker's) whose scheduled unmute another lift had already run could unmute a restriction set afterwards, such as an admin's. | `liftCaptchaMute` lifts only while the member has a scheduled unmute: every captcha mute has an attempt or one until it is lifted. | `MemberHoldNoLiftNeedsRow` → `AdminMuteKept` | `TestCaptchaLiftWithoutACaptchaMuteKeepsTheRestriction` |
| Found while fixing the same row. The worker can run a failing challenge's fallback unmute before its 24-hour mute is applied. The mute then started a new hold with nothing kept, and its end lifted the admin's mute. | `applyCaptchaFailureMute` keeps the member's restriction, as a new challenge does, when it finds no hold left. | `MemberHoldNoFailureMuteKeep` → `AdminMuteKept` | `TestCaptchaFailureMuteAfterItsUnmuteKeepsTheRestriction` |
| `ExtractJoinLeftStatusChange` returned "no change" whenever the status string was unchanged. It therefore dropped a held member's leave and rejoin (`restricted` → `restricted`, with `is_member` flipping). | Membership is `chat_status.IsMember`, compared before and after. | Lean: `held_leave`, `held_rejoin` | the restricted cases of `TestExtractJoinLeftStatusChange`, `TestHeldMemberLeavingEndsTheChallenge` |

`MemberHoldFixedKick` and `MemberHoldFixedMute` have every fix on, one for each failure action. Each
`MemberHoldNo*` config turns off one fix and must violate the invariant listed in `check_formal.sh`,
which shows that fix is needed.

Two fixes do not show up in the model. Turning off `ClassifierFixed` or `CreateClearsRows` still
passes, because the other fixes cover the invariants. They stay in the code for reasons the model
does not capture:

- The classifier fix is the `is_member` semantics that the Bot API documents and the Lean proof
  checks. Other leave work also depends on seeing the leave: fencing the join claim and ending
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
- **When an admin's mute lands.** `AdminMuteKept` covers a mute set while the member has no
  captcha state, with leave, pass and worker handlers still running. Three timings are outside it:
  - A mute set during a challenge is lifted with the challenge, as it always was.
  - A mute set between a join's status read and its attempt is not kept, because the join saw no
    restriction.
  - A mute set between a failing challenge's claim and its failure action is replaced by that
    action.
- **An admin's unmute during a challenge is not tracked.** If an admin unmutes the member while
  the challenge runs, the challenge's end still restores the restriction it kept, until that
  restriction's own `until_date`.
- **Telegram reads an `until_date` less than 30 seconds away as "forever".** So a kept restriction
  that close to its end is lifted, not restored, which can end it up to 30 s early.

## What is not proven

- **Code-to-model correspondence.** The models are hand-written abstractions of the Go code. Nothing
  checks that the Go code still matches them. The Go tests listed above guard the individual fixes,
  not the whole model.
- **Bounds.** The captcha model checks one member in one chat, at most two memberships (`K = 2`),
  and one instance each of the deadline, pass and worker handlers at a time. At most two replicas
  challenge one join, and only the last one: two copies of every join did not finish checking
  (over 40M states). In the real bot, the
  timer and the sweep can run together; their compare-and-delete claims let only one win, but the
  model does not interleave two of them. Refreshes, multi-round challenges, join-request captchas,
  bans and approvals are not modelled.
- **Safety only.** No fairness or liveness is checked. `NoStuckMute` says something remains that
  would lift a mute. It does not say the lift eventually happens: that relies on the unmute worker
  running and Telegram eventually accepting the call.
- **Everything else is unverified.** That includes the rest of the bot: locks, warns, federations,
  connections and backups. The opstate claims, the shutdown sequence and the migration runner were
  reviewed and the bugs below fixed, each with a Go test, but none of them is modelled.

## Fixed after code review

These came from reading the code during this work, not from a model. Each was confirmed by a Go test
that fails without its fix.

| Area | Bug (old behaviour) | Fixed behaviour | Go test |
| --- | --- | --- | --- |
| Shutdown | `jobs.StopContext` returned at the 10 s handler limit, so a tick still running could write after `PhaseDatabase` had closed the database. | The jobs drain cancels the ticks and returns only when the last one has. `Manager.Register` documents that rule for every drain. | `TestJobsDrainHoldsTheDatabaseCloseUntilTheTickInFlightReturns` |
| Shutdown | The `captchaUnmute` tick dropped its context and lifted every due row. | `unmuteExpiredCaptchaUsers` stops when the context is cancelled. | `TestUnmuteSweepStopsWhenCancelled` |
| Shutdown | The AI spam and federation drains returned at their deadline with work in flight, and the AI spam call ran under `context.Background()`. | At the deadline the AI spam call is cancelled; it counts as shed and the chat's breaker is not charged. Both drains then wait for their work. | `TestAISpamDrainContextCancelsAndWaitsAtDeadline`, `TestFederationDrainWaitsPastItsDeadline` |
| Shutdown | `httpserver.Server.Stop` stopped waiting for webhook dispatches after its grace period. | It keeps waiting past the grace. | `TestStopWaitsForADispatchThatOutlivesTheGrace` |
| Shutdown | Polling's stop could wait on the dispatcher before it had counted the last update the long poll handed over. That update then went unwaited, or sent on the closed limiter and panicked. | Stop waits until the dispatcher has counted every update it read, then for the handlers. | `TestUpdaterStopWaitsForAnUpdateHandedToTheDispatcher` |
| Shutdown | Stop signals were caught only from `WaitForShutdown` on, so a SIGTERM during startup killed the process with no drain. | `Manager.Listen` subscribes before the jobs start, and the signal is held until startup reaches the drains. | `TestSignalDuringStartupRunsTheShutdownSequence` |
| Rate limit | `SendLimiter.Do` was not capped by `MaxSendRetryAfter` when a pause began while it waited. | It gives up on such a pause too. | `TestSendLimiterDoGivesUpOnALongPauseThatBeginsWhileItWaits` |
| Migrations | The runner's session advisory lock does not hold behind PgBouncer in transaction-pooling mode. | Each migration transaction takes a transaction-scoped lock. | `TestMigrationLockHeldByTheApplyingTransaction` |
| Migrations | `migrate_psql.sh` checked whether a file was applied before taking the lock, so the loser of two concurrent runs failed. | It re-reads under the lock and skips a file another run applied. Needs psql 10 or later (`\if`). | `TestMigrateScriptConcurrentRunsApplyEachFileOnce` |
| Migrations | With `MIGRATIONS_DIR` set, the script stored checksums the bot rejects at startup. | The script cleans every source directory and hashes the source, as the bot does. | `TestMigrateScriptStoresTheBotsChecksum` |
| Migrations | A relative or unclean `MIGRATIONS_PATH` failed the runner's prefix check. | Both are accepted. | `TestRunMigrationFilesAcceptsRelativeAndUncleanPaths` |
| opstate | The local claim and payload maps were never swept. | A job sweeps expired entries every 5 minutes. | `TestSweepDropsExpiredLocalEntries` |
| opstate | Once Redis recovered, a duplicate `Acquire` on the replica that claimed during the outage won again. | That local claim keeps excluding until it expires or is released. | `TestClaimLocalStillExcludesAfterRedisRecovers` |
| Join claim | A leave cleared the join claim, so a copy of the join handled after the leave got a second welcome, captcha and join count. | The claim is stamped with the join's date and a leave fences it with its own (`opstate.ClaimAt`, `opstate.FenceAt`). | `TestMembershipIntakeLeaveEndsOnlyTheJoinBeforeIt`, `TestClaimAtFencesEpisodes` |
| Join claim | During a Redis outage a join ran only the guards, skipping the challenge and probation, because either could be sent twice. Telegram sends both updates of a join within milliseconds, so captcha was off for every newcomer for the whole outage. | The degraded claim (`ClaimLocal`) runs probation and the challenge and skips only the welcome. On one replica it still lets one update through, also after Redis recovers. Two replicas can each challenge the newcomer; the second attempt replaces the first. | `TestMembershipIntakeGivesEveryJoinOneVerdict` (the "Redis failing" cases), `TestMembershipIntakeChallengesAnOutageJoinOnce`; model: `MemberHoldOutage*` |
| Join claim | Found by the Tear model `join-claims`. A leave fenced while Redis was failing was kept only on the replica, and `ClaimAt` asked Redis alone once it answered again, so a rejoin lost its claim and skipped the challenge. | A fence Redis missed is sent to Redis before that replica's next `ClaimAt` on the key. | `TestClaimAtHonoursFenceRedisMissed`; Tear: `tear/opstate.tear.ts` |
| Captcha | Found while fixing the `Acquire` row. A Redis error during the missing-right notice's claim held the notice back for its 6 h cooldown after Redis recovered. | That claim is released at once. | `TestCaptchaRightsNoticeComesBackAfterRedisRecovers` |

## Still open

These need a decision or an operator's action; none is fixed in code.

- **Two replicas during a Redis outage** can each send a challenge for one join. The second
  replaces the first, but the first's prompt can stay in the chat with a dead button. No welcome is
  sent for a join claimed during an outage.
- **A leave fenced during a Redis outage reaches Redis only from the replica that handled it**, on
  that replica's next join claim for the member. A rejoin handled first by another replica loses
  its claim until the claim's 60 s TTL ends.
- **Joins in the same second.** Dates have one-second resolution. When a join, its leave and a
  rejoin share a second, the rejoin wins at the risk of a duplicate welcome or challenge.
- **Rolling deploys.** The join claim moved from `alita:recentJoinProcessing:*` to
  `alita:joinClaim:*`, so old and new replicas do not see each other's claims for up to 60 s.
- **Databases already migrated from a pre-cleaned `MIGRATIONS_DIR`** keep the cleaned files'
  checksums, which the bot rejected before this work too. Their `schema_migrations` checksums must
  be rewritten by hand.
- **The 60 s global shutdown deadline** exits with status 1 wherever shutdown has got to. When a
  drain never returns, the later phases do not run, the database close included; telemetry is still
  flushed by the exit handler.
- **A signal during startup** is held, but the startup steps keep running: in webhook mode
  `setWebhook` is still called, and a hung step delays the exit until its own timeout or a second
  signal.
- **opstate needs Redis 6.2 or later** (`GETDEL`, `ZRANGE ... REV`). The documented images run
  Redis 8.
