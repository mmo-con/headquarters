package testutil

import (
	"testing"
	"time"
)

// Next returns the result of next, which blocks, such as the Next method of
// the event queue of a scheduler. If next has not returned at deadline, it
// fails t with a message that names what it waited for, so that a missing
// event fails the test instead of hanging until the timeout of go test.
func Next[T any](t testing.TB, deadline time.Time, what string, next func() T) T {
	t.Helper()
	got := make(chan T, 1)
	go func() { got <- next() }()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case v := <-got:
		return v
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", what)
		var zero T
		return zero
	}
}
