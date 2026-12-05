//go:build testtools

package cache

import (
	"sync"
	"testing"

	gocache "github.com/eko/gocache/lib/v4/cache"
	"github.com/eko/gocache/lib/v4/marshaler"
)

func TestGetMarshalSetMarshalConcurrentAccess(t *testing.T) {
	withMemoryMarshaler(t)

	manager := gocache.New[any](newCacheMemoryStore())
	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)

	for range workers {
		go func() {
			defer wg.Done()
			SetMarshal(marshaler.New(manager))
			if GetMarshal() == nil {
				t.Error("GetMarshal() = nil after SetMarshal")
			}
		}()
	}
	wg.Wait()

	if GetMarshal() == nil {
		t.Fatal("GetMarshal() = nil after concurrent SetMarshal calls")
	}
}
