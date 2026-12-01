package shutdown

import (
	"cmp"
	"context"
	"os"
	"os/signal"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/utils/error_handling"
)

// handlerEntry is one registered drain. handlers stays sorted by phase, then
// by registration sequence descending, so iterating it forward runs phases in
// order and drains registered later first inside their phase.
type handlerEntry struct {
	name   string
	phase  Phase
	seq    int
	handle func(context.Context) error
}

type Manager struct {
	handlers        []handlerEntry
	mu              sync.RWMutex
	once            sync.Once
	shutdownStarted atomic.Bool

	listenOnce sync.Once
	// signalled receives the first stop signal once Listen has subscribed.
	signalled chan os.Signal
}

var (
	notifySignals = signal.Notify
	stopSignals   = signal.Stop
	// Runs logrus's exit handlers first, which flush telemetry.
	exitProcess     = log.StandardLogger().Exit
	shutdownTimeout = 60 * time.Second
)

// handlerTimeout bounds one handler: at the limit its context is cancelled
// and shutdown stops waiting for it, but the phase's barrier still waits for
// the goroutine to return before the next phase may start.
const handlerTimeout = 10 * time.Second

func NewManager() *Manager {
	return &Manager{
		handlers: make([]handlerEntry, 0),
	}
}

// Register adds a named drain to phase. Drains run in phase order — see
// Phases — and drains registered later run first inside one phase, so a drain
// that must precede another in the same phase registers after it.
//
// A drain cancels its work by the time its context ends, but returns only
// once that work has ended: the phase barrier waits for the drain, not for
// the work, so a drain that returns at its deadline lets the later phases,
// the database close included, run under work that may still write. The
// global deadline bounds a drain that never returns.
func (m *Manager) Register(name string, phase Phase, handler func(context.Context) error) {
	if m.shutdownStarted.Load() {
		log.Warnf("[Shutdown] Register(%s) called after shutdown started - handler may not run", name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := handlerEntry{name: name, phase: phase, seq: len(m.handlers), handle: handler}
	m.handlers = append(m.handlers, entry)
	slices.SortFunc(m.handlers, func(a, b handlerEntry) int {
		return cmp.Or(
			cmp.Compare(a.phase, b.phase),
			cmp.Compare(b.seq, a.seq),
		)
	})
}

// Listen subscribes the manager to the stop signals (SIGINT, SIGTERM). The
// first signal is held until WaitForShutdown takes it, so a signal during
// startup runs the drains once startup is done instead of killing the process
// under the work it has started. A second signal is not caught: the OS ends
// the process at once, during startup as during the drains. Listen is
// idempotent; WaitForShutdown calls it.
func (m *Manager) Listen() {
	m.listenOnce.Do(func() {
		sigChan := make(chan os.Signal, 1)
		m.signalled = make(chan os.Signal, 1)
		notifySignals(sigChan, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)
		go func() {
			defer error_handling.RecoverFromPanic("Listen", "shutdown")
			sig := <-sigChan
			stopSignals(sigChan)
			m.signalled <- sig
		}()
	})
}

// WaitForShutdown blocks until a stop signal, held since Listen or received
// now, and then shuts the process down; see shutdown.
func (m *Manager) WaitForShutdown() {
	m.Listen()
	sig := <-m.signalled
	log.Infof("[Shutdown] Received signal: %v", sig)

	m.shutdown()
}

func (m *Manager) executeHandler(ctx context.Context, entry handlerEntry) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Errorf("[Shutdown] Handler %q panicked: %v", entry.name, r)
		}
	}()
	return entry.handle(ctx)
}

// shutdown ends the process once, phase by phase. Inside a phase, handlers
// start in the sorted order; a handler that outlives handlerTimeout is
// abandoned to finish on its own, and the phase's barrier waits for it (and
// the global deadline) before the next phase starts. The database therefore
// never closes while a handler can still write, and a global timeout exits
// with exit(1) without running the database phase or any later one.
func (m *Manager) shutdown() {
	m.once.Do(func() {
		defer error_handling.RecoverFromPanic("shutdown", "shutdown")

		m.shutdownStarted.Store(true)
		log.Info("[Shutdown] Starting graceful shutdown...")

		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		m.mu.RLock()
		handlers := make([]handlerEntry, len(m.handlers))
		copy(handlers, m.handlers)
		m.mu.RUnlock()

		for i := 0; i < len(handlers); {
			if ctx.Err() != nil {
				log.Warnf("[Shutdown] Global timeout before phase %v, forcing exit", handlers[i].phase)
				exitProcess(1)
				return
			}
			phase := handlers[i].phase
			var abandoned []<-chan struct{}

			for ; i < len(handlers) && handlers[i].phase == phase; i++ {
				entry := handlers[i]
				hCtx, hCancel := context.WithTimeout(ctx, handlerTimeout)
				done := make(chan struct{})
				go func() {
					defer close(done)
					if err := m.executeHandler(hCtx, entry); err != nil {
						log.Errorf("[Shutdown] Handler %q error: %v", entry.name, err)
					}
				}()

				select {
				case <-done:
				case <-hCtx.Done():
					if ctx.Err() == nil {
						log.Warnf("[Shutdown] Handler %q timed out, abandoning it", entry.name)
					}
					abandoned = append(abandoned, done)
				}
				hCancel()

				if ctx.Err() != nil {
					log.Warn("[Shutdown] Global timeout, forcing exit")
					exitProcess(1)
					return
				}
			}

			for _, done := range abandoned {
				select {
				case <-done:
				case <-ctx.Done():
					log.Warnf("[Shutdown] Global timeout waiting for phase %v handlers, forcing exit", phase)
					exitProcess(1)
					return
				}
			}
		}

		log.Info("[Shutdown] Graceful shutdown completed")
		exitProcess(0)
	})
}
