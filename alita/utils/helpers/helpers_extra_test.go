package helpers

import (
	"fmt"
	"testing"
)

func TestAddCmdToDisableableThreadSafe(t *testing.T) {
	cmdsMu.Lock()
	orig := make([]string, len(DisableCmds))
	copy(orig, DisableCmds)
	cmdsMu.Unlock()

	defer func() {
		cmdsMu.Lock()
		DisableCmds = orig
		cmdsMu.Unlock()
	}()

	const n = 100
	done := make(chan bool, n)
	for i := 0; i < n; i++ {
		go func(idx int) {
			AddCmdToDisableable(fmt.Sprintf("concurrent_cmd_%d", idx))
			done <- true
		}(i)
	}
	for i := 0; i < n; i++ {
		<-done
	}

	cmdsMu.Lock()
	count := len(DisableCmds)
	cmdsMu.Unlock()

	if count != len(orig)+n {
		t.Fatalf("expected %d commands in DisableCmds, got %d", len(orig)+n, count)
	}
}
