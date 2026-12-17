package testutil

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// recorder records the message of Fatalf instead of ending the test.
type recorder struct {
	testing.TB
	failed string
}

func (r *recorder) Helper() {}

func (r *recorder) Fatalf(format string, args ...any) { r.failed = fmt.Sprintf(format, args...) }

func TestNextReturnsTheResult(t *testing.T) {
	r := &recorder{}
	if got := Next(r, time.Now().Add(10*time.Second), "a value", func() int { return 7 }); got != 7 || r.failed != "" {
		t.Errorf("got %d, failure %q", got, r.failed)
	}
}

// TestNextFailsAtItsDeadline checks that waiting for an event that never
// comes fails at the deadline with a message, instead of hanging.
func TestNextFailsAtItsDeadline(t *testing.T) {
	r := &recorder{}
	never := make(chan struct{})
	defer close(never)
	start := time.Now()
	Next(r, time.Now().Add(50*time.Millisecond), "the event", func() int { <-never; return 1 })
	if !strings.Contains(r.failed, "timed out waiting for the event") {
		t.Errorf("failure %q, want one that names the event", r.failed)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Next returned after %v", d)
	}
}
