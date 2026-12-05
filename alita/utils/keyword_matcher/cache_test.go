package keyword_matcher

import (
	"sync"
	"testing"
	"time"
)

func TestGetOrCreateMatcher(t *testing.T) {
	t.Parallel()

	t.Run("same chatID and patterns returns cached pointer", func(t *testing.T) {
		t.Parallel()

		c := newCache(time.Minute)
		patterns := []string{"foo", "bar"}
		m1 := c.GetOrCreateMatcher(200, patterns)
		m2 := c.GetOrCreateMatcher(200, patterns)
		if m1 != m2 {
			t.Error("expected same pointer for same chatID and patterns, got different instances")
		}
	})

	t.Run("same chatID with different patterns creates new matcher", func(t *testing.T) {
		t.Parallel()

		c := newCache(time.Minute)
		m1 := c.GetOrCreateMatcher(300, []string{"alpha"})
		m2 := c.GetOrCreateMatcher(300, []string{"beta"})
		if m1 == m2 {
			t.Error("expected different pointer for changed patterns, got same instance")
		}
	})

	t.Run("concurrent 10 goroutines", func(t *testing.T) {
		t.Parallel()

		c := newCache(time.Minute)
		patterns := []string{"concurrent", "test"}

		var wg sync.WaitGroup
		const goroutines = 10
		wg.Add(goroutines)

		matchers := make([]*KeywordMatcher, goroutines)
		for i := 0; i < goroutines; i++ {
			i := i
			go func() {
				defer wg.Done()
				matchers[i] = c.GetOrCreateMatcher(500, patterns)
			}()
		}

		wg.Wait()

		for i, m := range matchers {
			if m == nil {
				t.Errorf("goroutine %d got nil matcher", i)
			}
		}
	})
}

func TestCleanupExpired(t *testing.T) {
	t.Parallel()

	t.Run("expired entries removed with 1ms TTL after 5ms sleep", func(t *testing.T) {
		t.Parallel()

		c := newCache(time.Millisecond)
		c.GetOrCreateMatcher(1001, []string{"pattern"})

		time.Sleep(5 * time.Millisecond)

		c.cleanupExpired()

		c.mu.RLock()
		_, exists := c.matchers[1001]
		c.mu.RUnlock()

		if exists {
			t.Error("expected expired entry to be removed, but it still exists")
		}
	})

	t.Run("unexpired entries kept with 1h TTL", func(t *testing.T) {
		t.Parallel()

		c := newCache(time.Hour)
		c.GetOrCreateMatcher(1002, []string{"pattern"})

		c.cleanupExpired()

		c.mu.RLock()
		_, exists := c.matchers[1002]
		c.mu.RUnlock()

		if !exists {
			t.Error("expected unexpired entry to remain, but it was removed")
		}
	})
}
