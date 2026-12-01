package modules

import (
	"errors"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/utils/opstate"
	"github.com/divkix/Alita_Robot/alita/utils/stats"
)

// ErrChallengeDisabled signals the challenge adapter is disabled; the caller
// falls through to welcome, matching the historic greetings/captcha behavior.
var ErrChallengeDisabled = errors.New("challenge disabled")

// JoinOutcome is the one verdict membership intake gives a join.
type JoinOutcome int

const (
	JoinIgnore JoinOutcome = iota
	JoinWelcome
	JoinChallenge
	// JoinRemoved: a guard stage removed the member.
	JoinRemoved
	// JoinHeld: a guard stage kept the member from speaking (a mute).
	JoinHeld
)

// StageAnswer is what a guard stage did with a join.
type StageAnswer int

const (
	// StageNotApplicable: the guard has nothing against the member.
	StageNotApplicable StageAnswer = iota
	StageRemoved
	StageHeld
	// StageFailed: the guard tried and could not act; the member goes on to
	// the next stage as if it had not applied.
	StageFailed
)

// JoinStage is one guard of membership intake, run in order before the
// challenge or welcome. ctx is the join's update; its effective sender added
// user.
type JoinStage func(bot *gotgbot.Bot, ctx *ext.Context, user gotgbot.User) StageAnswer

// JoinClaim is who holds a join after the intake tried to claim it.
type JoinClaim int

const (
	// ClaimLost: another update or replica already took this join.
	ClaimLost JoinClaim = iota
	// ClaimShared: this update holds the claim every replica sees.
	ClaimShared
	// ClaimLocal: the shared claim failed, so this replica claimed the join
	// for itself. Everything but the welcome runs: another replica may hold
	// the same join, and a member let in unchecked is worse than a second
	// challenge, which replaces the first; a second welcome is only noise.
	ClaimLocal
)

type JoinInput struct {
	IsBotSelf      bool
	IsApproved     bool
	CaptchaEnabled bool
}

func DecideJoin(in JoinInput) JoinOutcome {
	if in.IsBotSelf {
		return JoinIgnore
	}
	if in.CaptchaEnabled && !in.IsApproved {
		return JoinChallenge
	}
	return JoinWelcome
}

type MembershipDeps struct {
	Claim      func(chatID, userID int64) JoinClaim
	IsApproved func(chatID, userID int64) bool
	// Count sees every join the intake claimed, before the stages and
	// whatever they do with it: a join wave is a raid whoever is in it.
	Count func(user gotgbot.User)
	// Stages are the guards, in order, run on Bot and Ctx. The first that
	// removes or holds the member ends the join.
	Bot       *gotgbot.Bot
	Ctx       *ext.Context
	Stages    []JoinStage
	Challenge func(user gotgbot.User) error
	Welcome   func(user gotgbot.User) error
	// Probation puts a member who is not approved on probation when the chat
	// has it on. It runs only for the update that won the join claim.
	Probation func(chatID int64, user gotgbot.User)
}

type joinErrorStage uint8

const (
	joinErrorChallenge joinErrorStage = iota
	joinErrorWelcome
)

type joinStageError struct {
	stage joinErrorStage
	cause error
}

func (e joinStageError) Error() string {
	switch e.stage {
	case joinErrorChallenge:
		return "join challenge failed: " + e.cause.Error()
	case joinErrorWelcome:
		return "join welcome failed: " + e.cause.Error()
	default:
		return "join processing failed: " + e.cause.Error()
	}
}

func (e joinStageError) Unwrap() error {
	return e.cause
}

func ProcessSingleJoin(chatID, botID int64, user gotgbot.User, captchaEnabled bool, deps MembershipDeps) (JoinOutcome, error) {
	if user.Id == botID {
		return JoinIgnore, nil
	}
	claim := ClaimShared
	if deps.Claim != nil {
		claim = deps.Claim(chatID, user.Id)
	}
	if claim == ClaimLost {
		return JoinIgnore, nil
	}
	if deps.Count != nil {
		deps.Count(user)
	}
	for _, stage := range deps.Stages {
		switch stage(deps.Bot, deps.Ctx, user) {
		case StageRemoved:
			return JoinRemoved, nil
		case StageHeld:
			return JoinHeld, nil
		case StageNotApplicable, StageFailed:
		}
	}
	// Both join updates (the new_chat_members service message and the
	// ChatMemberUpdated) funnel through this claim and only the winner gets
	// past it, so counting here records exactly one join per membership
	// change whichever update arrived first.
	stats.RecordJoin(chatID)
	approved := false
	if deps.IsApproved != nil {
		approved = deps.IsApproved(chatID, user.Id)
	}
	if !approved && deps.Probation != nil {
		deps.Probation(chatID, user)
	}
	switch DecideJoin(JoinInput{IsApproved: approved, CaptchaEnabled: captchaEnabled}) {
	case JoinChallenge:
		if deps.Challenge != nil {
			if err := deps.Challenge(user); err != nil {
				if errors.Is(err, ErrChallengeDisabled) {
					break
				}
				return JoinIgnore, joinStageError{stage: joinErrorChallenge, cause: err}
			}
			return JoinChallenge, nil
		}
		return JoinChallenge, nil
	default:
	}
	if claim == ClaimLocal {
		return JoinIgnore, nil
	}
	if deps.Welcome != nil {
		if err := deps.Welcome(user); err != nil {
			return JoinIgnore, joinStageError{stage: joinErrorWelcome, cause: err}
		}
	}
	return JoinWelcome, nil
}

// The join claim: one per chat and member, so one update on one replica
// processes a join. Only membership intake takes, keeps or ends it — its
// handlers in greetings.go and ProcessSingleJoin through deps.Claim. A guard
// never touches it; the federation watcher reports a ban through
// markJoinHandled. opstate owns the key, the Redis-absent fallback and the
// error policy.
//
// The claim is stamped with the join's date, and a leave fences it with its
// own date instead of dropping it (opstate.ClaimAt, opstate.FenceAt): the
// updates of one member run concurrently and in any order, so a copy of a
// join can be handled after the leave that ended it, and a leave after the
// rejoin that followed it. Either is a copy of a join already claimed; a
// join dated at or after the leave is the member's next join.
//
// The TTL must exceed the update processing budget (30s): a claim that
// expires while its update is still working lets the duplicate update
// through, and the newcomer is counted and greeted twice.
const recentJoinProcessTTL = 60 * time.Second

func joinClaimKey(chatID, userID int64) string {
	return opstate.Key("joinClaim", chatID, userID)
}

// claimJoin is membership intake's claim on the join dated date. A Redis
// error degrades to a claim local to this replica, under which the guards,
// probation and the challenge run but not the welcome, so an outage lets no
// newcomer in unchecked and greets no one twice. The local claim excludes the
// join's other update on this replica also once Redis answers again.
func claimJoin(chatID, userID, date int64) JoinClaim {
	switch opstate.ClaimAt(joinClaimKey(chatID, userID), date, recentJoinProcessTTL) {
	case opstate.ClaimShared:
		return ClaimShared
	case opstate.ClaimLocal:
		log.Debugf("[Membership] join claim for %s degraded to this replica", joinClaimKey(chatID, userID))
		return ClaimLocal
	default:
		return ClaimLost
	}
}

// markJoinHandled claims userID's join for a guard that removed them on
// another update dated date, so a later update of that join does nothing.
func markJoinHandled(chatID, userID, date int64) {
	claimJoin(chatID, userID, date)
}

// endJoinClaim fences the join claim at the date of the leave: a copy of
// the join before it still finds the join claimed, and the member's next
// join claims anew.
func endJoinClaim(chatID, userID, date int64) {
	opstate.FenceAt(joinClaimKey(chatID, userID), date, recentJoinProcessTTL)
}

// joinDate is the date of the join ctx reports: its ChatMemberUpdated's, or
// its new_chat_members message's.
func joinDate(ctx *ext.Context) int64 {
	if ctx.Update != nil && ctx.ChatMember != nil {
		return ctx.ChatMember.Date
	}
	if ctx.EffectiveMessage != nil {
		return ctx.EffectiveMessage.Date
	}
	return 0
}
