package monitoring

import (
	"io"
	"sync/atomic"
	"testing"

	log "github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
)

func findAction(t *testing.T, m *AutoRemediationManager, name string) remediationAction {
	t.Helper()
	for _, a := range m.actions {
		if a.name == name {
			return a
		}
	}
	t.Fatalf("action %q not found in manager.actions", name)
	return remediationAction{}
}

func TestBuiltInActionsAreSeverityOrdered(t *testing.T) {
	// Cannot run in parallel because it reads global config.AppConfig.

	manager := NewAutoRemediationManager(NewBackgroundStatsCollector())

	wantOrder := []struct {
		name     string
		severity int
	}{
		{"log_warning", 0},
		{"garbage_collection", 1},
		{"memory_cleanup", 2},
		{"restart_recommendation", 10},
	}

	if len(manager.actions) != len(wantOrder) {
		t.Fatalf("got %d actions, want %d", len(manager.actions), len(wantOrder))
	}

	for i, want := range wantOrder {
		got := manager.actions[i]
		if got.name != want.name || got.severity != want.severity {
			t.Fatalf("action[%d] = {%q, %d}, want {%q, %d}", i, got.name, got.severity, want.name, want.severity)
		}
		if i > 0 && manager.actions[i-1].severity >= got.severity {
			t.Fatalf("actions not in ascending severity order at index %d", i)
		}
	}
}

func TestBuiltInLoggingActionsReportResourceUsageAtTheirLevel(t *testing.T) {
	// Do not use t.Parallel() - tests global config and logger state.

	manager := NewAutoRemediationManager(NewBackgroundStatsCollector())

	logger := log.StandardLogger()
	prevOut, prevHooks := logger.Out, logger.ReplaceHooks(make(log.LevelHooks))
	logger.SetOutput(io.Discard)
	t.Cleanup(func() {
		logger.SetOutput(prevOut)
		logger.ReplaceHooks(prevHooks)
	})
	hook := logtest.NewLocal(logger)

	for _, tc := range []struct {
		action string
		level  log.Level
	}{
		{"log_warning", log.WarnLevel},
		{"restart_recommendation", log.ErrorLevel},
	} {
		hook.Reset()
		findAction(t, manager, tc.action).execute()

		entry := hook.LastEntry()
		if entry == nil || entry.Level != tc.level {
			t.Fatalf("%s logged %+v, want one entry at level %v", tc.action, entry, tc.level)
		}
		for _, field := range []string{"goroutines", "memory_mb"} {
			if _, ok := entry.Data[field]; !ok {
				t.Fatalf("%s log entry lacks %q field: %v", tc.action, field, entry.Data)
			}
		}
	}
}

func TestCheckAndRemediateExecutesLowestSeverityAction(t *testing.T) {
	// Do not use t.Parallel() - tests global config state.

	collector := NewBackgroundStatsCollector()
	collector.updateSystemMetrics(SystemMetrics{
		GoroutineCount: 200,
		MemoryAllocMB:  600,
		GCPauseMs:      75,
	})

	manager := NewAutoRemediationManager(collector)

	var lowExec, highExec int32
	// Ordered ascending by severity, mirroring the constructor invariant.
	manager.actions = []remediationAction{
		{name: "low", severity: 1, canExecute: func(SystemMetrics) bool { return true }, execute: func() { atomic.AddInt32(&lowExec, 1) }},
		{name: "high", severity: 5, canExecute: func(SystemMetrics) bool { return true }, execute: func() { atomic.AddInt32(&highExec, 1) }},
	}

	manager.checkAndRemediate()

	if atomic.LoadInt32(&lowExec) != 1 {
		t.Fatalf("low severity action executions = %d, want 1", lowExec)
	}
	if atomic.LoadInt32(&highExec) != 0 {
		t.Fatalf("high severity action executions = %d, want 0 (one action per cycle)", highExec)
	}
	if manager.shouldExecuteAction("low") {
		t.Fatal("executed action was not put on cooldown")
	}
}
