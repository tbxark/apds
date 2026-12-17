package distribution

import (
	"sync"
	"testing"
	"time"
)

func TestKeyedLocksSerializeOnlyTheSameKey(t *testing.T) {
	var locks keyedLocks
	unlockA := locks.lock("a")

	// Another key is not blocked by a held lock.
	done := make(chan struct{})
	go func() {
		locks.lock("b")()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("locking a different key blocked behind a held lock")
	}

	// The same key waits until it is released.
	acquired := make(chan struct{})
	go func() {
		locks.lock("a")()
		close(acquired)
	}()
	select {
	case <-acquired:
		t.Fatal("locking a held key did not block")
	case <-time.After(100 * time.Millisecond):
	}
	unlockA()
	select {
	case <-acquired:
	case <-time.After(2 * time.Second):
		t.Fatal("waiter was not released")
	}
}

func TestKeyedLocksForgetIdleKeys(t *testing.T) {
	var locks keyedLocks
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 20 {
				locks.lock("same")()
			}
		})
	}
	wg.Wait()
	if n := len(locks.held); n != 0 {
		t.Fatalf("%d lock entries leaked", n)
	}
}
