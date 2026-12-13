package tearbridge

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/antiflood"
	"github.com/divkix/Alita_Robot/alita/db/blacklists"
	"github.com/divkix/Alita_Robot/alita/db/disabling"
	"github.com/divkix/Alita_Robot/alita/db/federations"
	"github.com/divkix/Alita_Robot/alita/db/models"
	"github.com/divkix/Alita_Robot/alita/db/notes"
	"github.com/divkix/Alita_Robot/alita/db/reports"
	"github.com/divkix/Alita_Robot/alita/db/warns"
	"github.com/divkix/Alita_Robot/alita/utils/opstate"
)

// args is what every domain op takes: the trial's chat and users, and the
// op's own fields. Results name users and federations by their index in Users
// and Feds, never by id, so replies and snapshots compare equal across trials.
type args struct {
	Chat  int64    `json:"chat"`
	User  int64    `json:"user"`
	Users []int64  `json:"users"`
	Fed   string   `json:"fed"`
	Feds  []string `json:"feds"`
	Bool  bool     `json:"bool"`
	Int   int      `json:"int"`
	Str   string   `json:"str"`
	Strs  []string `json:"strs"`
	Hold  string   `json:"hold"` // "insert": stop before the op's first INSERT into its table
}

// outcome returns an error the repository reports as data, for the model to judge.
func outcome(err error) map[string]any {
	if err != nil {
		return map[string]any{"err": err.Error()}
	}
	return map[string]any{}
}

func indexes[T comparable](all, some []T) []int {
	out := []int{}
	for i, v := range all {
		if slices.Contains(some, v) {
			out = append(out, i)
		}
	}
	return out
}

func init() {
	// antiflood: the setters compare against the cached settings first.
	op("flood.set", func(ctx context.Context, a args) (any, error) {
		return outcome(antiflood.SetFloodContext(ctx, a.Chat, a.Int)), nil
	})
	op("flood.get", func(ctx context.Context, a args) (any, error) {
		return antiflood.GetFloodContext(ctx, a.Chat).Limit, nil
	})
	op("flood.observe", func(ctx context.Context, a args) (any, error) {
		var limits []int
		if err := db.DB.WithContext(ctx).Raw(`SELECT flood_limit FROM antiflood_settings WHERE chat_id = ?`, a.Chat).
			Scan(&limits).Error; err != nil {
			return nil, err
		}
		if len(limits) == 0 {
			return map[string]any{"limit": nil}, nil
		}
		return map[string]any{"limit": limits[0]}, nil
	})

	// warns
	op("warns.warn", func(_ context.Context, a args) (any, error) {
		n, _, err := warns.WarnUser(a.User, a.Chat, models.WarnEntry{Reason: "tear"})
		if err != nil {
			return outcome(err), nil
		}
		return map[string]any{"count": n}, nil
	})
	op("warns.remove", func(_ context.Context, a args) (any, error) {
		removed, err := warns.RemoveWarn(a.User, a.Chat)
		if err != nil {
			return outcome(err), nil
		}
		return map[string]any{"removed": removed}, nil
	})
	op("warns.reset", func(_ context.Context, a args) (any, error) {
		reset, err := warns.ResetUserWarns(a.User, a.Chat)
		if err != nil {
			return outcome(err), nil
		}
		return map[string]any{"reset": reset}, nil
	})
	op("warns.get", func(ctx context.Context, a args) (any, error) {
		n, _ := warns.GetWarnsContext(ctx, a.User, a.Chat)
		return map[string]any{"count": n}, nil
	})
	op("warns.resetAll", func(_ context.Context, a args) (any, error) {
		return outcome(warns.ResetAllChatWarns(a.Chat)), nil
	})
	op("warns.observe", func(ctx context.Context, a args) (any, error) {
		rows := make([]any, len(a.Users)) // num_warns by user, nil without a row
		for i, u := range a.Users {
			var n []int
			if err := db.DB.WithContext(ctx).Raw(`SELECT num_warns FROM warns_users WHERE chat_id = ? AND user_id = ?`, a.Chat, u).
				Scan(&n).Error; err != nil {
				return nil, err
			}
			if len(n) > 0 {
				rows[i] = n[0]
			}
		}
		listed, err := warns.ListChatWarns(a.Chat, 0, 0)
		if err != nil {
			return nil, err
		}
		return map[string]any{"rows": rows, "chatWarns": warns.GetAllChatWarns(a.Chat), "listed": len(listed)}, nil
	})

	// federations: Feds[0] is the trial's federation, the others its subscription targets.
	op("fed.setup", func(_ context.Context, a args) (any, error) {
		feds := []string{}
		for _, owner := range a.Users {
			fed, err := federations.CreateFederation(owner, "tear")
			if err != nil {
				return nil, err
			}
			feds = append(feds, fed.FedID)
		}
		return feds, nil
	})
	op("fed.subscribe", func(_ context.Context, a args) (any, error) {
		return outcome(federations.SubscribeFed(a.Fed, a.Str)), nil
	})
	op("fed.unsubscribe", func(_ context.Context, a args) (any, error) {
		return outcome(federations.UnsubscribeFed(a.Fed, a.Str)), nil
	})
	op("fed.fban", func(_ context.Context, a args) (any, error) {
		_, created, err := federations.Fban(a.Fed, a.User, a.Users[0], "tear")
		if err != nil {
			return outcome(err), nil
		}
		return map[string]any{"created": created}, nil
	})
	op("fed.unfban", func(_ context.Context, a args) (any, error) {
		return outcome(federations.Unfban(a.Fed, a.User)), nil
	})
	op("fed.observe", func(ctx context.Context, a args) (any, error) {
		var subs []string
		if err := db.DB.WithContext(ctx).Raw(`SELECT subscribed_fed_id FROM federation_subs WHERE fed_id = ?`, a.Fed).
			Scan(&subs).Error; err != nil {
			return nil, err
		}
		var banned []int64
		if err := db.DB.WithContext(ctx).Raw(`SELECT user_id FROM federation_bans WHERE fed_id = ?`, a.Fed).
			Scan(&banned).Error; err != nil {
			return nil, err
		}
		return map[string]any{"subs": len(subs), "subscribed": indexes(a.Feds, subs), "banned": indexes(a.Users, banned)}, nil
	})

	// The first write of a chat's settings creates their row.
	op("notes.private", func(_ context.Context, a args) (any, error) {
		return outcome(notes.TooglePrivateNote(a.Chat, a.Bool)), nil
	})
	op("disable.del", func(_ context.Context, a args) (any, error) {
		return outcome(disabling.ToggleDel(a.Chat, a.Bool)), nil
	})
	op("reports.status", func(_ context.Context, a args) (any, error) {
		return outcome(reports.SetChatReportStatus(a.Chat, a.Bool)), nil
	})
	op("reports.block", func(_ context.Context, a args) (any, error) {
		return outcome(reports.BlockReportUser(a.Chat, a.User)), nil
	})

	// blacklists
	op("bl.add", func(_ context.Context, a args) (any, error) {
		return runHeld("add "+a.Str, a.Hold, "blacklists", func() (any, error) {
			return outcome(blacklists.AddBlacklist(a.Chat, a.Str)), nil
		})
	})
	op("bl.bulk", func(_ context.Context, a args) (any, error) {
		return runHeld("bulk "+strings.Join(a.Strs, ","), a.Hold, "blacklists", func() (any, error) {
			return outcome(blacklists.AddBlacklistBulk(a.Chat, a.Strs)), nil
		})
	})
	op("bl.action", func(_ context.Context, a args) (any, error) {
		return runHeld("action "+a.Str, "", "", func() (any, error) {
			return outcome(blacklists.SetBlacklistAction(a.Chat, a.Str, 0)), nil
		})
	})
	op("bl.observe", func(ctx context.Context, a args) (any, error) {
		type row struct {
			Word   string `json:"word"`
			Action string `json:"action"`
		}
		rows := []row{}
		err := db.DB.WithContext(ctx).Raw(`SELECT word, action FROM blacklists WHERE chat_id = ? ORDER BY word`, a.Chat).
			Scan(&rows).Error
		return map[string]any{"rows": rows, "held": heldLabels()}, err
	})

	// opstate: join claims and leave fences, keyed by the trial's namespace.
	op("op.claim", func(_ context.Context, a args) (any, error) {
		switch opstate.ClaimAt(opstate.Key("tear", a.Str), int64(a.Int), time.Minute) {
		case opstate.ClaimShared:
			return "shared", nil
		case opstate.ClaimLocal:
			return "local", nil
		default:
			return "lost", nil
		}
	})
	op("op.fence", func(_ context.Context, a args) (any, error) {
		opstate.FenceAt(opstate.Key("tear", a.Str), int64(a.Int), time.Minute)
		return "fenced", nil
	})
	op("op.observe", func(context.Context, args) (any, error) {
		return map[string]any{"down": redisDown()}, nil
	})
}
