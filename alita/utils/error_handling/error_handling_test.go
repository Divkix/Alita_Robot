package error_handling

import (
	"sync/atomic"
	"testing"
)

func TestRecoverFromPanic_InvokesOnErrorCallback(t *testing.T) {
	// Do not use t.Parallel() - tests global state

	var called atomic.Bool
	SetOnErrorCallback(func() {
		called.Store(true)
	})
	defer SetOnErrorCallback(nil)

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer RecoverFromPanic("testFunc", "testMod")
		panic("test panic")
	}()
	<-done

	if !called.Load() {
		t.Error("onErrorCallback should have been invoked after panic recovery")
	}
}
