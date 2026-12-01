------------------------------- MODULE MemberHold -------------------------------
(* The captcha hold of one member in one chat.

   Code modelled (alita/modules unless noted):
     - SendCaptcha (captcha.go): read the member, create the attempt under the
       member lock (replacing an older attempt and the member's scheduled
       unmutes), restrict, then arm the prompt or roll back
       (rollBackMutedCaptcha).
     - leftMember (greetings.go) and endCaptchaOnLeave (captcha_settle.go).
     - The timeout (timer or sweep) and failCaptchaMember: claim the attempt,
       read the member, apply the chat's failure action
       (executeCaptchaFailureAction).
     - A right answer: CompleteCaptchaAttemptAtomic, then liftCaptchaMute.
     - unmuteExpiredCaptchaUsers: liftCaptchaMute for each due row.
     - ExtractJoinLeftStatusChange (alita/utils/chat_status): which
       ChatMemberUpdated updates reach the leave handler.
     - WithMemberLock and lockMember (alita/db/captcha/repository.go).

   Telegram facts the model relies on:
     - A restriction survives a leave. The member becomes "restricted" with
       is_member = false, and is still restricted when they rejoin.
     - unbanChatMember(only_if_banned = false), the kick, removes the member
       and their restrictions.
     - Updates run concurrently, so a leave's handler can run after the
       handler of a later rejoin.

   Every claim is a compare-and-delete by attempt id, which is how the
   repository's *Atomic functions work. A row is captcha_muted_users,
   identified by a version (its unmute_at); rowHold marks a 24-hour failure
   mute, whose unmute_at lies in the future.

   Each Boolean fix constant switches one fix on. MemberHoldFixed*.cfg turn
   them all on and model the code now; MemberHoldBuggy*.cfg turn them all off
   and model the code before; MemberHoldNo*.cfg turn one off each.
   formal/README.md lists what each config must report.
 *)
EXTENDS Naturals

CONSTANTS
    K,                 \* memberships: join 1, leave 1, join 2, ...
    Action,            \* the chat's failure action
    ClassifierFixed,   \* restricted -> restricted with is_member flipping is a join or leave
    GoneCheckFixed,    \* failCaptchaMember treats a restricted non-member as gone and lifts the mute
    LeaveFence,        \* a leave settles only an attempt created before the leave
    LeaveReleases,     \* a leave releases the challenge (lifts the mute) and keeps the rows
    CreateClearsRows,  \* a new attempt deletes the member's older scheduled unmutes
    MemberLock,        \* every captcha unmute decides and acts under the member lock (liftHold)
    TransientErrors,   \* an unmute call can fail transiently, leaving the row for the worker
    AdminMutes         \* the environment: an admin may mute the member outside any challenge

ASSUME /\ K \in Nat /\ K >= 1
       /\ Action \in {"kick", "mute"}
       /\ \A b \in {ClassifierFixed, GoneCheckFixed, LeaveFence, LeaveReleases,
                    CreateClearsRows, MemberLock,
                    TransientErrors, AdminMutes} : b \in BOOLEAN

None == 0
M == 1..K

VARIABLES
    \* Telegram
    k, inChat, muted, clock, leftAt, leftRestricted,
    \* captcha_attempts: at most one row per member (unique index)
    att, attCreated, armed, nextId,
    \* ghost: the Telegram membership the attempt was created in
    attK,
    \* captcha_muted_users: at most one row per member (unique index)
    row, rowHold, nextVer,
    \* the handlers
    jpc, jAtt, lpc, lAtt, lCreated, lK, tpc, tAtt, ppc, pAtt, wpc, wRow,
    \* a failure action applied to someone who had already left
    punishedGone,
    \* a leave settled the challenge of a later membership
    wrongSettle,
    \* an admin muted the member; the restriction is theirs, not the captcha's
    adminHold

tg     == <<k, inChat, muted, clock, leftAt, leftRestricted>>
attv   == <<att, attCreated, armed, nextId, attK>>
rowv   == <<row, rowHold, nextVer>>
joinv  == <<jpc, jAtt>>
leavev == <<lpc, lAtt, lCreated, lK>>
timev  == <<tpc, tAtt>>
passv  == <<ppc, pAtt>>
workv  == <<wpc, wRow>>
vars   == <<tg, attv, rowv, joinv, leavev, timev, passv, workv, punishedGone,
           wrongSettle, adminHold>>

Init ==
    /\ k = 0 /\ inChat = FALSE /\ muted = FALSE /\ clock = 0
    /\ leftAt = [i \in M |-> 0] /\ leftRestricted = [i \in M |-> FALSE]
    /\ att = None /\ attCreated = 0 /\ armed = FALSE /\ nextId = 1 /\ attK = 0
    /\ row = None /\ rowHold = FALSE /\ nextVer = 1
    /\ jpc = [i \in M |-> "wait"] /\ jAtt = [i \in M |-> None]
    /\ lpc = [i \in M |-> "wait"] /\ lAtt = [i \in M |-> None]
    /\ lCreated = [i \in M |-> 0] /\ lK = [i \in M |-> 0]
    /\ tpc = "idle" /\ tAtt = None
    /\ ppc = "idle" /\ pAtt = None
    /\ wpc = "idle" /\ wRow = None
    /\ punishedGone = FALSE
    /\ wrongSettle = FALSE
    /\ adminHold = FALSE

\* Upsert of the member's row (createMutedUser); hold marks a 24-hour mute.
Schedule(hold) == row' = nextVer /\ nextVer' = nextVer + 1 /\ rowHold' = hold
\* The fallback unmute a claim schedules in its transaction (unmute_at = now).
\* The upsert replaces any row of the member, including a 24-hour mute's.
Fallback == Schedule(FALSE)
\* DeleteMutedUser.
ClearRows == row' = None /\ rowHold' = FALSE /\ UNCHANGED nextVer

\* liftCaptchaMute before the fix: unmute, then delete the row. A transient
\* error keeps the row and the mute for the worker to retry.
Lift == \/ muted' = FALSE /\ ClearRows
        \/ TransientErrors /\ UNCHANGED <<muted, rowv>>

\* A hold is still owed: a pending attempt, or a 24-hour failure mute that is
\* not yet due.
Owed == att # None \/ (row # None /\ rowHold)

\* liftHold, the fix: under the member lock (pg_advisory_xact_lock on
\* "chat:user", which attempt creation and the 24-hour mute also take), lift
\* only if no hold is owed. Claims run outside the lock; they only end holds, so a claim inside
\* the locked section never turns a correct lift into a wrong one. The unmute call runs inside the lock, so
\* it lands before any later creation's restrict. A transient error leaves a
\* row for the worker.
LockedLift ==
    IF Owed
    THEN UNCHANGED <<muted, rowv>>
    ELSE \/ muted' = FALSE /\ ClearRows
         \/ /\ TransientErrors /\ UNCHANGED muted
            /\ IF row = None THEN Schedule(FALSE) ELSE UNCHANGED rowv

AnyLift == IF MemberLock THEN LockedLift ELSE Lift

------------------------------------------------------------------------------
(* Telegram: the member joins and leaves. A leave records whether they left
   restricted, which decides how Telegram reports it. *)

UserJoins ==
    /\ ~inChat /\ k < K
    /\ k' = k + 1 /\ inChat' = TRUE /\ clock' = clock + 1
    /\ UNCHANGED <<muted, leftAt, leftRestricted, attv, rowv, joinv, leavev,
                   timev, passv, workv, punishedGone, wrongSettle, adminHold>>

LeaveNow(restricted) ==
    /\ inChat' = FALSE /\ clock' = clock + 1
    /\ leftAt' = [leftAt EXCEPT ![k] = clock + 1]
    /\ leftRestricted' = [leftRestricted EXCEPT ![k] = restricted]

UserLeaves ==
    /\ inChat
    /\ LeaveNow(muted)
    /\ UNCHANGED <<k, muted, attv, rowv, joinv, leavev, timev, passv, workv,
                   punishedGone, wrongSettle, adminHold>>

\* An admin mutes the member (/mute) while no captcha state or handler exists
\* for them. An admin mute during a challenge is lifted with the challenge, as
\* it always was, so it is not modelled.
AdminMute ==
    /\ AdminMutes /\ inChat /\ ~adminHold /\ att = None /\ row = None
    /\ \A i \in M : /\ jpc[i] = "done" \/ (jpc[i] = "wait" /\ k < i)
                    /\ lpc[i] = "done" \/ (lpc[i] = "wait" /\ leftAt[i] = 0)
    /\ tpc = "idle" /\ ppc = "idle" /\ wpc = "idle"
    /\ muted' = TRUE /\ adminHold' = TRUE
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, joinv,
                   leavev, timev, passv, workv, punishedGone, wrongSettle>>

------------------------------------------------------------------------------
(* SendCaptcha for join j. Joins also arrive as the new_chat_members service
   message, which the classifier does not filter, so every join is handled. *)

JoinCheck(j) ==
    /\ jpc[j] = "wait" /\ k >= j
    /\ jpc' = [jpc EXCEPT ![j] = IF inChat THEN "create" ELSE "done"]
    /\ UNCHANGED <<tg, attv, rowv, jAtt, leavev, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

JoinCreate(j) ==
    /\ jpc[j] = "create"
    /\ att' = nextId /\ nextId' = nextId + 1 /\ attCreated' = clock /\ armed' = FALSE
    /\ attK' = k
    \* The new challenge supersedes older holds: passing it lets the member in,
    \* as before the fix.
    /\ IF CreateClearsRows THEN ClearRows ELSE UNCHANGED rowv
    /\ jAtt' = [jAtt EXCEPT ![j] = nextId]
    /\ jpc' = [jpc EXCEPT ![j] = "mute"]
    /\ UNCHANGED <<tg, leavev, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

JoinMute(j) ==
    /\ jpc[j] = "mute"
    /\ muted' = TRUE
    /\ jpc' = [jpc EXCEPT ![j] = "arm"]
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, jAtt,
                   leavev, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

\* The prompt is sent and UpdateCaptchaAttemptMessageID records it. Only an
\* armed attempt can time out or be tapped. When the attempt is gone (settled
\* or replaced between the create and the restrict), the old rollback settles
\* it again, which cannot claim it, so the mute stays. With MemberLock, the
\* rollback runs liftHold, which lifts unless a hold is still owed.
JoinArm(j) ==
    /\ jpc[j] = "arm"
    /\ jpc' = [jpc EXCEPT ![j] = "done"]
    /\ IF att = jAtt[j]
       THEN /\ armed' = TRUE
            /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, muted, rowv>>
       ELSE /\ UNCHANGED armed
            /\ IF MemberLock THEN LockedLift ELSE UNCHANGED <<muted, rowv>>
            /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted>>
    /\ UNCHANGED <<att, attCreated, nextId, attK, jAtt, leavev, timev, passv, workv,
                   punishedGone, wrongSettle, adminHold>>

------------------------------------------------------------------------------
(* leftMember for leave l. *)

\* Whether the leave releases the challenge (lifts its mute) and keeps the rows.
\* This cannot depend on how the leave was reported: SendCaptcha's restrict can
\* land after the member left, so a "member -> left" leave can still leave a
\* captcha restriction behind. Bans are not modelled; the code keeps the old
\* "left" ending for a banned member, because lifting a mute could undo the ban.
Releases(l) == LeaveReleases

LeaveStart(l) ==
    /\ lpc[l] = "wait" /\ leftAt[l] # 0
    \* Before the fix, ExtractJoinLeftStatusChange dropped restricted -> restricted.
    /\ lpc' = [lpc EXCEPT ![l] =
                  IF ~ClassifierFixed /\ leftRestricted[l] THEN "done" ELSE "read"]
    /\ UNCHANGED <<tg, attv, rowv, joinv, lAtt, lCreated, lK, timev, passv, workv,
                   punishedGone, wrongSettle, adminHold>>

LeaveRead(l) ==
    /\ lpc[l] = "read"
    /\ lAtt' = [lAtt EXCEPT ![l] = att]
    /\ lCreated' = [lCreated EXCEPT ![l] = attCreated]
    /\ lK' = [lK EXCEPT ![l] = attK]
    /\ lpc' = [lpc EXCEPT ![l] = "claim"]
    /\ UNCHANGED <<tg, attv, rowv, joinv, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

LeaveClaim(l) ==
    /\ lpc[l] = "claim"
    /\ IF /\ lAtt[l] # None /\ att = lAtt[l]
          /\ (~LeaveFence \/ lCreated[l] < leftAt[l])
       THEN /\ att' = None /\ armed' = FALSE
            /\ wrongSettle' = (wrongSettle \/ lK[l] > l)
            /\ IF Releases(l) THEN Fallback ELSE UNCHANGED rowv
            /\ lpc' = [lpc EXCEPT ![l] = IF Releases(l) THEN "lift" ELSE "rows"]
       ELSE /\ UNCHANGED <<att, armed, rowv, wrongSettle>>
            /\ lpc' = [lpc EXCEPT ![l] = "rows"]
    /\ UNCHANGED <<tg, attCreated, nextId, attK, joinv, lAtt, lCreated, lK, timev,
                   passv, workv, punishedGone, adminHold>>

LeaveLift(l) ==
    /\ lpc[l] = "lift"
    /\ AnyLift
    /\ lpc' = [lpc EXCEPT ![l] = "rows"]
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, joinv, lAtt,
                   lCreated, lK, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

\* Before the fix, a leave deletes the rows because "a member who left has
\* nothing to unmute". Telegram keeps a restriction across a leave, so after
\* the fix the rows stay and the worker lifts the mute they schedule.
LeaveRows(l) ==
    /\ lpc[l] = "rows"
    /\ IF Releases(l) THEN UNCHANGED rowv ELSE ClearRows
    /\ lpc' = [lpc EXCEPT ![l] = "done"]
    /\ UNCHANGED <<tg, attv, joinv, lAtt, lCreated, lK, timev, passv, workv,
                   punishedGone, wrongSettle, adminHold>>

------------------------------------------------------------------------------
(* The timeout: the timer or the sweep runs settleCaptchaAttempt with
   captchaFailed. The claim schedules a fallback unmute in the same
   transaction. *)

TimeoutStart ==
    /\ tpc = "idle" /\ att # None /\ armed
    /\ tAtt' = att /\ tpc' = "claim"
    /\ UNCHANGED <<tg, attv, rowv, joinv, leavev, passv, workv, punishedGone, wrongSettle, adminHold>>

TimeoutClaim ==
    /\ tpc = "claim"
    /\ IF att = tAtt
       THEN /\ att' = None /\ armed' = FALSE /\ Fallback /\ tpc' = "act"
       ELSE /\ UNCHANGED <<att, armed, rowv>> /\ tpc' = "idle"
    /\ UNCHANGED <<tg, attCreated, nextId, attK, joinv, leavev, tAtt, passv, workv,
                   punishedGone, wrongSettle, adminHold>>

\* failCaptchaMember: getChatMember, then the failure action.
TimeoutAct ==
    /\ tpc = "act"
    /\ LET leftHeld == ~inChat /\ muted   \* status restricted, is_member false
           seenGone == ~inChat /\ (~muted \/ GoneCheckFixed)
       IN \/ /\ seenGone /\ leftHeld
             /\ AnyLift
             /\ tpc' = "idle"
             /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, punishedGone, adminHold>>
          \/ /\ seenGone /\ ~leftHeld
             /\ ClearRows
             /\ tpc' = "idle"
             /\ UNCHANGED <<tg, punishedGone, adminHold>>
          \/ /\ ~seenGone /\ Action = "kick"
             /\ punishedGone' = (punishedGone \/ ~inChat)
             /\ muted' = FALSE
             /\ IF inChat
                THEN LeaveNow(FALSE) /\ UNCHANGED k
                ELSE UNCHANGED <<k, inChat, clock, leftAt, leftRestricted>>
             /\ ClearRows
             /\ adminHold' = FALSE   \* a kick ends every restriction, an admin's too
             /\ tpc' = "idle"
          \/ /\ ~seenGone /\ Action = "mute"
             \* executeCaptchaFailureAction writes the 24-hour row, then restricts;
             \* with MemberLock both happen inside the member lock.
             /\ punishedGone' = (punishedGone \/ ~inChat)
             /\ Schedule(TRUE)
             /\ IF MemberLock
                THEN muted' = TRUE /\ tpc' = "idle"
                ELSE UNCHANGED muted /\ tpc' = "mute"
             /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, adminHold>>
    /\ UNCHANGED <<attv, joinv, leavev, tAtt, passv, workv, wrongSettle>>

TimeoutMute ==
    /\ tpc = "mute"
    /\ muted' = TRUE /\ tpc' = "idle"
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, joinv,
                   leavev, tAtt, passv, workv, punishedGone, wrongSettle, adminHold>>

------------------------------------------------------------------------------
(* The member taps the right answer. *)

PassStart ==
    /\ ppc = "idle" /\ att # None /\ armed /\ inChat
    /\ pAtt' = att /\ ppc' = "claim"
    /\ UNCHANGED <<tg, attv, rowv, joinv, leavev, timev, workv, punishedGone, wrongSettle, adminHold>>

PassClaim ==
    /\ ppc = "claim"
    /\ IF att = pAtt
       THEN /\ att' = None /\ armed' = FALSE /\ Fallback /\ ppc' = "lift"
       ELSE /\ UNCHANGED <<att, armed, rowv>> /\ ppc' = "idle"
    /\ UNCHANGED <<tg, attCreated, nextId, attK, joinv, leavev, timev, pAtt, workv,
                   punishedGone, wrongSettle, adminHold>>

\* Before the fix, the lift's two calls: unmute, then DeleteMutedUser.
PassLift ==
    /\ ppc = "lift"
    /\ IF MemberLock
       THEN LockedLift /\ ppc' = "idle"
       ELSE /\ \/ muted' = FALSE /\ ppc' = "unrow"
               \/ TransientErrors /\ UNCHANGED muted /\ ppc' = "idle"  \* the worker retries
            /\ UNCHANGED rowv
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, joinv,
                   leavev, timev, pAtt, workv, punishedGone, wrongSettle, adminHold>>

PassUnrow ==
    /\ ppc = "unrow"
    /\ ClearRows /\ ppc' = "idle"
    /\ UNCHANGED <<tg, attv, joinv, leavev, timev, pAtt, workv, punishedGone, wrongSettle, adminHold>>

------------------------------------------------------------------------------
(* unmuteExpiredCaptchaUsers, one row per tick. A 24-hour row may be due at
   any later point, so the worker may read any row. *)

\* A 24-hour mute's row comes due. Timing assumption: 24 hours do not pass
\* between executeCaptchaFailureAction writing the row and its restrict.
HoldDue ==
    /\ row # None /\ rowHold /\ tpc # "mute"
    /\ rowHold' = FALSE
    /\ UNCHANGED <<tg, attv, row, nextVer, joinv, leavev, timev, passv, workv,
                   punishedGone, wrongSettle, adminHold>>

WorkerRead ==
    /\ wpc = "idle" /\ row # None /\ ~rowHold
    /\ wRow' = row /\ wpc' = "lift"
    /\ UNCHANGED <<tg, attv, rowv, joinv, leavev, timev, passv, punishedGone, wrongSettle, adminHold>>

\* With MemberLock the worker runs liftHold for the member, which replaces
\* the separate delete, re-check and re-mute.
WorkerLift ==
    /\ wpc = "lift"
    /\ IF MemberLock
       THEN LockedLift /\ wpc' = "idle"
       ELSE /\ \/ muted' = FALSE /\ wpc' = "del"
               \/ TransientErrors /\ UNCHANGED muted /\ wpc' = "idle"  \* next tick
            /\ UNCHANGED rowv
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, joinv,
                   leavev, timev, passv, wRow, punishedGone, wrongSettle, adminHold>>

\* DeleteMutedUserIfUnchanged.
WorkerDel ==
    /\ wpc = "del"
    /\ IF row = wRow
       THEN ClearRows /\ wpc' = "idle"
       ELSE UNCHANGED rowv /\ wpc' = "recheck"
    /\ UNCHANGED <<tg, attv, joinv, leavev, timev, passv, wRow, punishedGone, wrongSettle, adminHold>>

\* Before the fix: a row with a later unmute_at triggers a separate re-mute
\* call.
WorkerRecheck ==
    /\ wpc = "recheck"
    /\ UNCHANGED muted
    /\ wpc' = IF row # None /\ row > wRow THEN "remute" ELSE "idle"
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, joinv,
                   leavev, timev, passv, wRow, punishedGone, wrongSettle, adminHold>>

WorkerRemute ==
    /\ wpc = "remute"
    /\ muted' = TRUE /\ wpc' = "idle"
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, joinv,
                   leavev, timev, passv, wRow, punishedGone, wrongSettle, adminHold>>

------------------------------------------------------------------------------

Next ==
    \/ UserJoins \/ UserLeaves \/ AdminMute
    \/ \E j \in M : JoinCheck(j) \/ JoinCreate(j) \/ JoinMute(j) \/ JoinArm(j)
    \/ \E l \in M : LeaveStart(l) \/ LeaveRead(l) \/ LeaveClaim(l)
                    \/ LeaveLift(l) \/ LeaveRows(l)
    \/ TimeoutStart \/ TimeoutClaim \/ TimeoutAct \/ TimeoutMute
    \/ PassStart \/ PassClaim \/ PassLift \/ PassUnrow
    \/ HoldDue \/ WorkerRead \/ WorkerLift \/ WorkerDel \/ WorkerRecheck \/ WorkerRemute

Spec == Init /\ [][Next]_vars

------------------------------------------------------------------------------
(* Properties *)

TypeOK ==
    /\ k \in 0..K /\ inChat \in BOOLEAN /\ muted \in BOOLEAN
    /\ att \in Nat /\ row \in Nat /\ rowHold \in BOOLEAN /\ adminHold \in BOOLEAN
    /\ tpc \in {"idle", "claim", "act", "mute"}
    /\ ppc \in {"idle", "claim", "lift", "unrow"}
    /\ wpc \in {"idle", "lift", "del", "recheck", "remute"}

\* A failure action never hits someone who left before it ran
\* (failCaptchaMember: "A member who is gone ... gets nothing").
GoneGetsNothing == ~punishedGone

\* Something always remains that will lift a captcha mute: a pending attempt,
\* whose ending lifts it, or a row, which the worker lifts. Otherwise the
\* member stays muted for good, including after they rejoin. The only
\* exception is a SendCaptcha between its restrict and its arm step, which
\* handles the mute itself. An admin's mute is not the captcha's to lift.
NoStuckMute ==
    muted => (adminHold \/ att # None \/ row # None \/ \E j \in M : jpc[j] = "arm")

\* The captcha never lifts a mute it did not impose; only a kick, the failure
\* action, ends it. NOT a guarantee of the code: MemberHoldAdminMute.cfg shows
\* the member leaving and rejoining, and the new challenge's pass lifting the
\* admin's mute (formal/README.md, "Found and not fixed").
AdminMuteKept == adminHold => muted

\* Every handler has finished and no update is waiting.
Quiescent ==
    /\ \A j \in M : jpc[j] = "done" \/ (jpc[j] = "wait" /\ k < j)
    /\ \A l \in M : lpc[l] = "done" \/ (lpc[l] = "wait" /\ leftAt[l] = 0)
    /\ tpc = "idle" /\ ppc = "idle" /\ wpc = "idle"

\* A leave never settles a challenge created after it, which would be the
\* challenge of a later membership. Settling it lets the member in unsolved.
LeaveSettlesOwn == ~wrongSettle

\* Once the handlers have settled, a member in the chat with a challenge pending
\* is muted.
NoBypass == Quiescent => ~(inChat /\ att # None /\ ~muted)

\* State-space bound: the attempt and row counters stay finite.
Bounded == nextId <= K + 1 /\ nextVer <= 3 * K + 2
=============================================================================
