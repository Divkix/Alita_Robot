package tearbridge

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/utils/jobs"
)

// A gate holds the first Redis command named cmd on key, or with cmd "insert"
// the first INSERT into the table key, until it is released, so a model can
// stop an operation between two of its steps and run another one in the gap.
type gate struct {
	cmd, key string
	reached  chan struct{}
	release  chan struct{}
	expired  bool // the command's context ended before the release
}

// heldOp is an operation stopped at its gate.
type heldOp struct {
	gate   *gate
	label  string
	done   chan struct{}
	result any
	err    error
}

var holds struct {
	sync.Mutex
	armed   []*gate
	held    []*heldOp
	blocked []*heldOp // operations waiting behind a held one, with no gate
	down    bool      // every Redis command fails, as in an outage
}

var errRedisDown = errors.New("tearbridge: redis is down")

type gateHook struct{}

func (gateHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (gateHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		if redisDown() {
			for _, cmd := range cmds {
				cmd.SetErr(errRedisDown)
			}
			return errRedisDown
		}
		return next(ctx, cmds)
	}
}

func (gateHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if args := cmd.Args(); len(args) >= 2 {
			key, _ := args[1].(string)
			waitAtGate(ctx, cmd.Name(), key)
		}
		if redisDown() {
			return errRedisDown
		}
		return next(ctx, cmd)
	}
}

// gateInserts holds an INSERT at its gate before GORM sends it.
func gateInserts(context.Context) error {
	return db.DB.Callback().Create().Before("gorm:create").Register("tearbridge:gate", func(tx *gorm.DB) {
		waitAtGate(tx.Statement.Context, "insert", tx.Statement.Table)
	})
}

func redisDown() bool {
	holds.Lock()
	defer holds.Unlock()
	return holds.down
}

// waitAtGate blocks while a gate armed for cmd and key holds the caller.
func waitAtGate(ctx context.Context, cmd, key string) {
	holds.Lock()
	var g *gate
	for i, a := range holds.armed {
		if a.cmd == cmd && a.key == key {
			g = a
			holds.armed = append(holds.armed[:i], holds.armed[i+1:]...)
			break
		}
	}
	holds.Unlock()
	if g == nil {
		return
	}
	close(g.reached)
	select {
	case <-g.release:
	case <-ctx.Done():
		holds.Lock()
		g.expired = true
		holds.Unlock()
	}
}

// blockWait is how long an operation sent while another is held may run
// before it counts as waiting behind that one, such as on a lock it took.
const blockWait = 50 * time.Millisecond

// runHeld runs f with a gate on the first cmd it sends for key. It returns as
// soon as f is stopped at the gate ({"held": true}) or has finished. With no
// cmd, f runs ungated, but while another operation is held an f still running
// after blockWait is reported as {"held": true, "blocked": true}, and the
// release of the held operations reports its result.
func runHeld(label, cmd, key string, f func() (any, error)) (any, error) {
	if cmd == "" {
		holds.Lock()
		anyHeld := len(holds.held) > 0
		holds.Unlock()
		if !anyHeld {
			return f()
		}
		h := &heldOp{label: label, done: make(chan struct{})}
		go h.run(f)
		select {
		case <-h.done:
			return h.result, h.err
		case <-time.After(blockWait):
			holds.Lock()
			holds.blocked = append(holds.blocked, h)
			holds.Unlock()
			return map[string]any{"held": true, "blocked": true}, nil
		}
	}
	g := &gate{cmd: cmd, key: key, reached: make(chan struct{}), release: make(chan struct{})}
	h := &heldOp{gate: g, label: label, done: make(chan struct{})}
	holds.Lock()
	holds.armed = append(holds.armed, g)
	holds.Unlock()
	go h.run(f)
	select {
	case <-g.reached:
		holds.Lock()
		holds.held = append(holds.held, h)
		holds.Unlock()
		return map[string]any{"held": true}, nil
	case <-h.done:
		holds.Lock()
		for i, a := range holds.armed {
			if a == g {
				holds.armed = append(holds.armed[:i], holds.armed[i+1:]...)
				break
			}
		}
		holds.Unlock()
		return h.result, h.err
	}
}

func (h *heldOp) run(f func() (any, error)) {
	defer close(h.done)
	defer func() {
		if p := recover(); p != nil {
			h.err = fmt.Errorf("panic: %v", p)
		}
	}()
	h.result, h.err = f()
}

// outcome is the release's report of h, which has finished.
func (h *heldOp) outcome() map[string]any {
	r := map[string]any{"op": h.label, "result": h.result}
	if h.err != nil {
		r["error"] = h.err.Error()
	}
	holds.Lock()
	if h.gate != nil && h.gate.expired {
		r["expired"] = true
	}
	holds.Unlock()
	return r
}

// heldLabels lists the operations stopped at a gate.
func heldLabels() []string {
	holds.Lock()
	defer holds.Unlock()
	labels := []string{}
	for _, h := range holds.held {
		labels = append(labels, h.label)
	}
	return labels
}

type releaseArgs struct {
	Label string `json:"label"` // the operation to release; empty releases every one
}

func init() {
	setups = append(setups, gateInserts)
	op("release", func(_ context.Context, a releaseArgs) (any, error) {
		holds.Lock()
		var picked, kept []*heldOp
		for _, h := range holds.held {
			if a.Label == "" || h.label == a.Label {
				picked = append(picked, h)
			} else {
				kept = append(kept, h)
			}
		}
		holds.held = kept
		holds.Unlock()
		if a.Label != "" && len(picked) == 0 {
			return nil, fmt.Errorf("no operation is held as %q", a.Label)
		}
		results := []map[string]any{}
		for _, h := range picked {
			close(h.gate.release)
			<-h.done
			results = append(results, h.outcome())
		}
		// The operations blocked behind the released ones finish now; one
		// still blocked behind an operation held on waits for its release.
		holds.Lock()
		blocked := holds.blocked
		holds.blocked = nil
		holds.Unlock()
		for _, h := range blocked {
			select {
			case <-h.done:
				results = append(results, h.outcome())
			case <-time.After(5 * time.Second):
				holds.Lock()
				holds.blocked = append(holds.blocked, h)
				holds.Unlock()
			}
		}
		return results, nil
	})
	op("redis.down", func(_ context.Context, a struct {
		Down bool `json:"down"`
	}) (any, error) {
		holds.Lock()
		defer holds.Unlock()
		holds.down = a.Down
		return a.Down, nil
	})
	// job.tick runs one tick of a registered periodic job, as its ticker would.
	op("job.tick", func(ctx context.Context, a struct {
		Name string `json:"name"`
	}) (any, error) {
		if !jobs.TickForTest(ctx, a.Name) {
			return nil, fmt.Errorf("job.tick: no job %q", a.Name)
		}
		return a.Name, nil
	})
}
