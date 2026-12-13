// Package tearbridge serves the repository's real code to the Tear model tests
// in tear/. It is a test binary so it builds with the testtools helpers, and it
// serves only when TEAR_BRIDGE is set: under go test it is an empty package.
//
// The protocol is JSON lines. A request on stdin is {"id","op","args"}; each runs
// in its own goroutine, so requests overlap as concurrent handlers do. A reply
// on stdout is {"id","result"} or {"id","error"} or {"id","panic"}, prefixed by
// marker so that output from the code under test can't be read as a reply.
package tearbridge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"sync"
	"testing"

	"github.com/divkix/Alita_Robot/alita/db"
	"github.com/divkix/Alita_Robot/alita/db/chats"
	"github.com/divkix/Alita_Robot/alita/db/user"
	"github.com/divkix/Alita_Robot/alita/utils/cache"
)

const marker = "\x1etear "

func TestMain(m *testing.M) {
	if os.Getenv("TEAR_BRIDGE") == "" {
		os.Exit(m.Run())
	}
	os.Exit(serve())
}

type handler func(ctx context.Context, args json.RawMessage) (any, error)

var (
	ops    = map[string]handler{}
	setups []func(ctx context.Context) error
)

// op registers a handler whose JSON args decode into A.
func op[A any](name string, f func(ctx context.Context, args A) (any, error)) {
	ops[name] = func(ctx context.Context, raw json.RawMessage) (any, error) {
		var args A
		if len(raw) != 0 {
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, fmt.Errorf("%s: decode args: %w", name, err)
			}
		}
		return f(ctx, args)
	}
}

type request struct {
	ID   int64           `json:"id"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args"`
}

type reply struct {
	ID     int64  `json:"id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	Panic  string `json:"panic,omitempty"`
}

func serve() int {
	if db.DB == nil {
		fmt.Fprintln(os.Stderr, "tearbridge: no database: set DATABASE_URL and ALITA_TEST_DATABASE=true")
		return 2
	}
	if err := cache.InitCache(); err != nil {
		fmt.Fprintln(os.Stderr, "tearbridge: redis:", err)
		return 2
	}
	cache.GetRedisClient().AddHook(gateHook{})
	ctx := context.Background()
	for _, setup := range setups {
		if err := setup(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "tearbridge: setup:", err)
			return 2
		}
	}

	var writeMu sync.Mutex
	write := func(r reply) {
		line, err := json.Marshal(r)
		if err != nil {
			line, _ = json.Marshal(reply{ID: r.ID, Error: "encode reply: " + err.Error()})
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = os.Stdout.WriteString(marker + string(line) + "\n")
	}
	write(reply{ID: 0, Result: "ready"})

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<10), 16<<20)
	for in.Scan() {
		var req request
		if err := json.Unmarshal(in.Bytes(), &req); err != nil {
			fmt.Fprintln(os.Stderr, "tearbridge: bad request:", err)
			continue
		}
		go func() { write(handle(ctx, req)) }()
	}
	return 0
}

func handle(ctx context.Context, req request) (r reply) {
	r.ID = req.ID
	defer func() {
		if p := recover(); p != nil {
			r.Result, r.Error = nil, ""
			r.Panic = fmt.Sprintf("%v\n%s", p, debug.Stack())
		}
	}()
	h := ops[req.Op]
	if h == nil {
		r.Error = "unknown op " + req.Op
		return r
	}
	result, err := h(ctx, req.Args)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Result = result
	return r
}

// warmPool opens a few database connections at once and leaves them idle, as
// a running bot's pool is. Overlapping requests then race on their queries
// rather than on dialing PostgreSQL, also in a fresh process that replays a
// failure.
func warmPool(ctx context.Context) error {
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { errs[i] = db.DB.WithContext(ctx).Exec(`SELECT pg_sleep(0.05)`).Error })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// The namespace keeps trials apart in a database that outlives them: every
// open hands out a fresh chat and fresh users, from a sequence two replicas
// share, and creates their rows as the bot's update handling does.
func init() {
	setups = append(setups, func(ctx context.Context) error {
		return db.DB.WithContext(ctx).Exec(`CREATE SEQUENCE IF NOT EXISTS tear_namespace`).Error
	}, warmPool)
	op("open", func(ctx context.Context, _ struct{}) (any, error) {
		holds.Lock()
		holds.down = false
		holds.Unlock()
		var n int64
		if err := db.DB.WithContext(ctx).Raw(`SELECT nextval('tear_namespace')`).Scan(&n).Error; err != nil {
			return nil, err
		}
		chat := -(1_000_000_000_000 + n*100)
		if err := chats.EnsureChatInDb(chat, "tear"); err != nil {
			return nil, err
		}
		users := make([]int64, 8)
		for i := range users {
			users[i] = 1_000_000_000 + n*100 + int64(i)
			if err := user.EnsureUserInDb(users[i], "", ""); err != nil {
				return nil, err
			}
		}
		return map[string]any{"ns": fmt.Sprintf("t%d", n), "chat": chat, "users": users}, nil
	})
}
