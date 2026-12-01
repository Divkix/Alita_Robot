------------------------------- MODULE MemberHold -------------------------------
(* The captcha hold of one member in one chat.

   Code modelled (alita/modules unless noted):
     - SendCaptcha (captcha.go), Copies times for the last join: read the member,
       create the attempt under the member lock (replacing an older attempt
       and the member's scheduled unmutes, and keeping a restriction found
       with no captcha hold),
       restrict under the lock while the attempt is pending (muteForCaptcha),
       then arm the prompt or roll back.
     - leftMember (greetings.go) and endCaptchaOnLeave (captcha_settle.go).
     - The timeout (timer or sweep) and failCaptchaMember: claim the attempt,
       read the member, apply the chat's failure action
       (executeCaptchaFailureAction, applyCaptchaFailureMute).
     - A right answer: CompleteCaptchaAttemptAtomic, then liftCaptchaMute.
     - unmuteExpiredCaptchaUsers: liftCaptchaMute for each due row, which
       restores a kept restriction (releaseCaptchaMute).
     - An admin's mute (AdminMutes): a restriction the captcha did not impose.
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
    Copies,            \* SendCaptcha runs for join K: 2 when two replicas each claim it during a Redis outage
    Action,            \* the chat's failure action
    ClassifierFixed,   \* restricted -> restricted with is_member flipping is a join or leave
    GoneCheckFixed,    \* failCaptchaMember treats a restricted non-member as gone and lifts the mute
    LeaveFence,        \* a leave settles only an attempt created before the leave
    LeaveReleases,     \* a leave releases the challenge (lifts the mute) and keeps the rows
    CreateClearsRows,  \* a new attempt deletes the member's older scheduled unmutes
    MemberLock,        \* every captcha unmute decides and acts under the member lock (liftHold)
    MuteNeedsAttempt,  \* SendCaptcha mutes under the member lock, only while its attempt is pending
    LiftNeedsRow,      \* liftHold lifts only while the member has a scheduled unmute
    KeepRestriction,   \* a challenge keeps the joiner's non-captcha restriction and restores it
    FailureMuteKeeps,  \* a failure mute with no hold left keeps the member's restriction too
    TransientErrors,   \* an unmute call can fail transiently, leaving the row for the worker
    AdminMutes         \* the environment: an admin may mute the member outside any challenge

ASSUME /\ K \in Nat /\ K >= 1
       /\ Copies \in {1, 2}
       /\ Action \in {"kick", "mute"}
       /\ \A b \in {ClassifierFixed, GoneCheckFixed, LeaveFence, LeaveReleases,
                    CreateClearsRows, MemberLock, MuteNeedsAttempt, LiftNeedsRow,
                    KeepRestriction, FailureMuteKeeps, TransientErrors,
                    AdminMutes} : b \in BOOLEAN

None == 0
M == 1..K
\* The join handlers: membership and copy. Only the last join is copied, which
\* bounds the state space.
H == (M \X {1}) \cup ({K} \X (1..Copies))

VARIABLES
    \* Telegram
    k, inChat, muted, clock, leftAt, leftRestricted,
    \* captcha_attempts: at most one row per member (unique index)
    att, attCreated, armed, nextId,
    \* ghost: the Telegram membership the attempt was created in
    attK,
    \* captcha_muted_users: at most one row per member (unique index), and
    \* captcha_kept_restrictions: keptRec, the member's restriction from before
    \* the challenge (the admin's mute), restored when the hold ends
    row, rowHold, nextVer, keptRec,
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
rowv   == <<row, rowHold, nextVer, keptRec>>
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
    /\ row = None /\ rowHold = FALSE /\ nextVer = 1 /\ keptRec = FALSE
    /\ jpc = [h \in H |-> "wait"] /\ jAtt = [h \in H |-> None]
    /\ lpc = [i \in M |-> "wait"] /\ lAtt = [i \in M |-> None]
    /\ lCreated = [i \in M |-> 0] /\ lK = [i \in M |-> 0]
    /\ tpc = "idle" /\ tAtt = None
    /\ ppc = "idle" /\ pAtt = None
    /\ wpc = "idle" /\ wRow = None
    /\ punishedGone = FALSE
    /\ wrongSettle = FALSE
    /\ adminHold = FALSE

\* Upsert of the member's row (createMutedUser); hold marks a 24-hour mute.
Schedule(hold) == row' = nextVer /\ nextVer' = nextVer + 1 /\ rowHold' = hold /\ UNCHANGED keptRec
\* The fallback unmute a claim schedules in its transaction (unmute_at = now).
\* The upsert replaces any row of the member, including a 24-hour mute's.
Fallback == Schedule(FALSE)
\* DeleteMutedUser and EndHold: the row and the kept restriction go.
ClearRows == row' = None /\ rowHold' = FALSE /\ keptRec' = FALSE /\ UNCHANGED nextVer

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
\* With LiftNeedsRow it lifts only while a row exists: every captcha mute has
\* an attempt or a row until it is lifted, so without one the restriction is
\* someone else's or already lifted. With KeepRestriction the lift restores
\* the kept restriction (muted stays TRUE) instead of unmuting.
LockedLift ==
    IF Owed \/ (LiftNeedsRow /\ row = None)
    THEN UNCHANGED <<muted, rowv>>
    ELSE \/ muted' = (KeepRestriction /\ keptRec) /\ ClearRows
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

\* An admin mutes the member (/mute) while they have no captcha state. Leave,
\* pass and worker handlers may still be running and lift late. Not modelled,
\* and documented in formal/README.md: an admin mute during a challenge, which
\* is lifted with the challenge as it always was; one between a join's status
\* read and its attempt, which the challenge does not keep; and one between a
\* failing challenge's claim and its failure action, which the action replaces.
AdminMute ==
    /\ AdminMutes /\ inChat /\ ~adminHold /\ att = None /\ row = None
    /\ \A h \in H : jpc[h] = "done" \/ (jpc[h] = "wait" /\ k < h[1])
    /\ tpc \in {"idle", "claim"}
    /\ muted' = TRUE /\ adminHold' = TRUE
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, joinv,
                   leavev, timev, passv, workv, punishedGone, wrongSettle>>

------------------------------------------------------------------------------
(* SendCaptcha for copy j = <<membership, copy>> of a join. Joins also arrive
   as the new_chat_members service message, which the classifier does not
   filter, so every join is handled. The join claim lets one update through;
   during a Redis outage each replica claims the join for itself, so with
   Copies = 2 two replicas run SendCaptcha for join K concurrently. *)

\* getChatMember: "createR" when the joiner is restricted, so the attempt
\* creation reads the restriction again under the lock.
JoinCheck(j) ==
    /\ jpc[j] = "wait" /\ k >= j[1]
    /\ jpc' = [jpc EXCEPT ![j] = IF ~inChat THEN "done" ELSE IF muted THEN "createR" ELSE "create"]
    /\ UNCHANGED <<tg, attv, rowv, jAtt, leavev, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

\* Under the member lock. With KeepRestriction and no captcha hold (no attempt,
\* no row), a restriction is someone else's: a joiner seen restricted keeps it
\* (read again here), and any older record is dropped. Under a hold the record
\* carries over.
JoinCreate(j) ==
    /\ jpc[j] \in {"create", "createR"}
    /\ att' = nextId /\ nextId' = nextId + 1 /\ attCreated' = clock /\ armed' = FALSE
    /\ attK' = k
    \* The new challenge supersedes older holds: passing it lets the member in,
    \* as before the fix.
    /\ IF CreateClearsRows THEN row' = None /\ rowHold' = FALSE ELSE UNCHANGED <<row, rowHold>>
    /\ keptRec' = IF KeepRestriction /\ att = None /\ row = None
                  THEN jpc[j] = "createR" /\ muted
                  ELSE keptRec
    /\ UNCHANGED nextVer
    /\ jAtt' = [jAtt EXCEPT ![j] = nextId]
    /\ jpc' = [jpc EXCEPT ![j] = "mute"]
    /\ UNCHANGED <<tg, leavev, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

\* With MuteNeedsAttempt the restrict runs under the member lock and only
\* while the attempt is pending, so a claim's lift, which takes the lock after
\* the claim, lands after it.
JoinMute(j) ==
    /\ jpc[j] = "mute"
    /\ IF MuteNeedsAttempt /\ att # jAtt[j] THEN UNCHANGED muted ELSE muted' = TRUE
    /\ jpc' = [jpc EXCEPT ![j] = "arm"]
    /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, attv, rowv, jAtt,
                   leavev, timev, passv, workv, punishedGone, wrongSettle, adminHold>>

\* The prompt is sent and UpdateCaptchaAttemptMessageID records it. Only an
\* armed attempt can time out or be tapped. When the attempt is gone (settled
\* or replaced between the create and the restrict), the old rollback settles
\* it again, which cannot claim it, so the mute stays. With MemberLock, the
\* rollback runs liftHold, which lifts unless a hold is still owed. With
\* MuteNeedsAttempt the claimer's own lift came after the mute, so the
\* rollback only settles.
JoinArm(j) ==
    /\ jpc[j] = "arm"
    /\ jpc' = [jpc EXCEPT ![j] = "done"]
    /\ IF att = jAtt[j]
       THEN /\ armed' = TRUE
            /\ UNCHANGED <<k, inChat, clock, leftAt, leftRestricted, muted, rowv>>
       ELSE /\ UNCHANGED armed
            /\ IF MemberLock /\ ~MuteNeedsAttempt THEN LockedLift ELSE UNCHANGED <<muted, rowv>>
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
             /\ row' = nextVer /\ nextVer' = nextVer + 1 /\ rowHold' = TRUE
             \* applyCaptchaFailureMute: with no hold left (the worker already ran
             \* the claim's fallback unmute, and no newer attempt began), the
             \* member's restriction now is someone else's, which the mute keeps.
             /\ keptRec' = IF FailureMuteKeeps /\ MemberLock /\ att = None /\ row = None
                           THEN muted ELSE keptRec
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
    /\ UNCHANGED <<tg, attv, row, nextVer, keptRec, joinv, leavev, timev, passv, workv,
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
    \/ \E j \in H : JoinCheck(j) \/ JoinCreate(j) \/ JoinMute(j) \/ JoinArm(j)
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
    /\ keptRec \in BOOLEAN
    /\ tpc \in {"idle", "claim", "act", "mute"}
    /\ ppc \in {"idle", "claim", "lift", "unrow"}
    /\ \A j \in H : jpc[j] \in {"wait", "create", "createR", "mute", "arm", "done"}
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
    muted => (adminHold \/ att # None \/ row # None \/ \E j \in H : jpc[j] = "arm")

\* The captcha never lifts a mute it did not impose; only a kick, the failure
\* action, ends it, including after the member leaves and rejoins.
AdminMuteKept == adminHold => muted

\* The kept restriction is never the captcha's own mute: restoring that would
\* mute the member for good.
KeptIsAdmins == keptRec => adminHold

\* Every handler has finished and no update is waiting.
Quiescent ==
    /\ \A j \in H : jpc[j] = "done" \/ (jpc[j] = "wait" /\ k < j[1])
    /\ \A l \in M : lpc[l] = "done" \/ (lpc[l] = "wait" /\ leftAt[l] = 0)
    /\ tpc = "idle" /\ ppc = "idle" /\ wpc = "idle"

\* A leave never settles a challenge created after it, which would be the
\* challenge of a later membership. Settling it lets the member in unsolved.
LeaveSettlesOwn == ~wrongSettle

\* Once the handlers have settled, a member in the chat with a challenge pending
\* is muted.
NoBypass == Quiescent => ~(inChat /\ att # None /\ ~muted)

\* State-space bound: the attempt and row counters stay finite.
Bounded == nextId <= K + Copies /\ nextVer <= 3 * K + 2
=============================================================================
