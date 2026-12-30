package serve

// Tests for T2 concurrency (F14): the discard running-check and the store
// delete must be atomic with respect to run registration — a new run can
// never start between the check and the delete, and a running session is
// refused without invoking the delete.

import (
	"errors"
	"testing"
	"time"
)

// TestRunRegistryDiscardIsAtomicWithRegister pins F14: while a discard holds
// the registry's atomic check-and-delete section, a concurrent register for
// the same session cannot slip in between the running check and the delete.
func TestRunRegistryDiscardIsAtomicWithRegister(t *testing.T) {
	r := newRunRegistry()
	entered := make(chan struct{})
	release := make(chan struct{})
	discardDone := make(chan error, 1)
	go func() {
		discardDone <- r.discard("sess-atomic", func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("discard never reached the delete step")
	}
	registerDone := make(chan error, 1)
	go func() {
		registerDone <- r.register("sess-atomic", func() {})
	}()
	select {
	case err := <-registerDone:
		t.Fatalf("register completed (%v) while the discard check-and-delete was in flight: not atomic", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-discardDone; err != nil {
		t.Fatalf("discard: %v", err)
	}
	select {
	case err := <-registerDone:
		if err != nil {
			t.Fatalf("register after discard: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("register never completed after the discard released the registry")
	}
}

// TestRunRegistryDiscardRefusesRunningWithoutDeleting pins the other half of
// F14: a session with a live run is refused with ErrSessionRunning and the
// delete function never runs.
func TestRunRegistryDiscardRefusesRunningWithoutDeleting(t *testing.T) {
	r := newRunRegistry()
	if err := r.register("sess-live-atomic", func() {}); err != nil {
		t.Fatalf("register: %v", err)
	}
	invoked := false
	err := r.discard("sess-live-atomic", func() error {
		invoked = true
		return nil
	})
	if !errors.Is(err, ErrSessionRunning) {
		t.Fatalf("discard of a running session: err = %v, want ErrSessionRunning", err)
	}
	if invoked {
		t.Error("the delete function ran for a running session")
	}
}
