package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// collect drains events until n final events have arrived.
func collect(t *testing.T, s *Scheduler, n int) []Event {
	t.Helper()
	var final []Event
	deadline := time.After(10 * time.Second)
	got := make(chan []Event)
	for len(final) < n {
		go func() { got <- s.Events.Next() }()
		select {
		case evs := <-got:
			for _, e := range evs {
				if e.Result.Status.Final() {
					final = append(final, e)
				}
			}
		case <-deadline:
			t.Fatalf("only %d of %d jobs finished", len(final), n)
		}
	}
	return final
}

// The tests that depend on the order of the goroutines of the scheduler
// run in a synctest bubble: its clock advances only when every goroutine
// is blocked, so that the work that the jobs simulate with time.Sleep takes
// no time, and synctest.Wait returns once every job has run as far as it
// can.

func TestParallelismLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewScheduler(map[Kind]int{KindFetch: 2})
		if peak := runConcurrent(t, s, 8); peak != 2 {
			t.Fatalf("peak parallelism %d, want the limit 2", peak)
		}
		s.SetLimits(map[Kind]int{KindFetch: 1})
		if peak := runConcurrent(t, s, 4); peak != 1 {
			t.Fatalf("peak parallelism %d after lowering the limit to 1", peak)
		}
	})
}

// TestJobsUseTheirParallelism verifies that jobs actually run concurrently up
// to the limit: each job waits until the limit is reached, so a scheduler that
// serialized them would time out.
func TestJobsUseTheirParallelism(t *testing.T) {
	const limit = 3
	s := NewScheduler(map[Kind]int{KindInspect: limit})
	var running atomic.Int32
	full := make(chan struct{})
	var js []Job
	for i := 0; i < 2*limit; i++ {
		js = append(js, Job{Kind: KindInspect, RepositoryID: domain.RepositoryID(rune('a' + i)),
			Run: func(context.Context) (any, error) {
				if running.Add(1) == limit {
					close(full)
				}
				select {
				case <-full:
				case <-time.After(5 * time.Second):
					return nil, errors.New("jobs did not run concurrently")
				}
				return nil, nil
			}})
	}
	s.Submit(js)
	for _, e := range collect(t, s, len(js)) {
		if e.Result.Error != nil {
			t.Fatal(e.Result.Error)
		}
	}
}

// runConcurrent runs n fetch jobs of distinct stores and returns the peak
// number of jobs that ran at the same time.
func runConcurrent(t *testing.T, s *Scheduler, n int) int32 {
	t.Helper()
	var running, peak atomic.Int32
	var js []Job
	for i := 0; i < n; i++ {
		js = append(js, Job{Kind: KindFetch, StoreID: domain.StoreID(rune('a' + i)), Mutating: true,
			Run: func(context.Context) (any, error) {
				n := running.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				time.Sleep(20 * time.Millisecond)
				running.Add(-1)
				return nil, nil
			}})
	}
	s.Submit(js)
	collect(t, s, n)
	return peak.Load()
}

func TestStoreLockSerializesMutatingJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewScheduler(map[Kind]int{KindFetch: 4})
		var running, peak atomic.Int32
		job := Job{Kind: KindFetch, StoreID: "same", Mutating: true, Run: func(context.Context) (any, error) {
			if n := running.Add(1); n > peak.Load() {
				peak.Store(n)
			}
			time.Sleep(20 * time.Millisecond)
			running.Add(-1)
			return nil, nil
		}}
		s.Submit([]Job{job, job, job})
		collect(t, s, 3)
		if peak.Load() != 1 {
			t.Fatalf("jobs of the same store ran concurrently: %d", peak.Load())
		}
	})
}

// TestHandoverLockBlocksJobs checks that a mutating job waits for the store
// that a handover holds: once every goroutine is blocked, the job has been
// queued but has not started.
func TestHandoverLockBlocksJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewScheduler(map[Kind]int{KindFetch: 1})
		if !s.Locks.TryLock("store") {
			t.Fatal("lock must be free")
		}
		var ran atomic.Bool
		s.Submit([]Job{{Kind: KindFetch, StoreID: "store", Mutating: true, Run: func(context.Context) (any, error) {
			ran.Store(true)
			return nil, nil
		}}})
		synctest.Wait()
		for _, e := range s.Events.Next() {
			if e.Result.Status != domain.StatusQueued {
				t.Fatalf("the job must wait for the store during the handover: %s", e.Result.Status)
			}
		}
		if ran.Load() {
			t.Fatal("job ran during the handover")
		}
		if s.Locks.TryLock("store") {
			t.Fatal("TryLock must fail while the store is locked")
		}
		s.Locks.Unlock("store")
		collect(t, s, 1)
		if !ran.Load() {
			t.Fatal("job did not run after the handover")
		}
	})
}

func TestCancelTimeoutSkipAndFailure(t *testing.T) {
	synctest.Test(t, testCancelTimeoutSkipAndFailure)
}

func testCancelTimeoutSkipAndFailure(t *testing.T) {
	s := NewScheduler(map[Kind]int{KindFetch: 1})
	block := Job{Kind: KindFetch, Run: func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	id := s.Submit([]Job{block, block})
	// The first job runs, and the second waits for the slot of the first.
	synctest.Wait()
	s.Cancel(id)
	for _, e := range collect(t, s, 2) {
		if e.Result.Status != domain.StatusCancelled {
			t.Errorf("status = %s, want cancelled", e.Result.Status)
		}
	}

	timeout := block
	timeout.Timeout = 30 * time.Millisecond
	skip := Job{Kind: KindFetch, Run: func(context.Context) (any, error) { return nil, &SkipError{Reason: "no"} }}
	fail := Job{Kind: KindFetch, Run: func(context.Context) (any, error) { return nil, errors.New("boom") }}
	s.Submit([]Job{timeout, skip, fail})
	got := map[int]domain.OperationStatus{}
	for _, e := range collect(t, s, 3) {
		got[e.JobID] = e.Result.Status
		if e.JobID == 0 && (e.Result.Error == nil || e.Result.Error.Error() != "timed out after 30ms") {
			t.Errorf("timeout error: %v", e.Result.Error)
		}
	}
	if got[0] != domain.StatusFailed || got[1] != domain.StatusSkipped || got[2] != domain.StatusFailed {
		t.Fatalf("statuses = %v", got)
	}
}

// TestJobOfAKindWithoutLimitFails checks that a job whose kind has no
// parallelism limit does not run: without a pool it would run unbounded,
// past the process budget. It fails with an error that names the kind, also
// after the limits of other kinds were replaced, and a kind that gets its
// limit later runs.
func TestJobOfAKindWithoutLimitFails(t *testing.T) {
	s := NewScheduler(map[Kind]int{KindFetch: 1})
	var ran atomic.Int32
	job := Job{Kind: KindDetail, StoreID: "s", Mutating: true, Run: func(context.Context) (any, error) {
		ran.Add(1)
		return nil, nil
	}}
	check := func(when string) {
		t.Helper()
		s.Submit([]Job{job, job})
		for _, e := range collect(t, s, 2) {
			var missing *NoLimitError
			if e.Result.Status != domain.StatusFailed || !errors.As(e.Result.Error, &missing) || missing.Kind != KindDetail {
				t.Errorf("%s: result = %s %v, want failed for the missing limit of the kind", when, e.Result.Status, e.Result.Error)
			}
			if !e.Result.StartedAt.IsZero() {
				t.Errorf("%s: the job must not be reported as started", when)
			}
		}
		if n := ran.Load(); n != 0 {
			t.Errorf("%s: %d jobs ran without a limit", when, n)
		}
	}
	check("without a limit")
	s.SetLimits(map[Kind]int{KindFetch: 2})
	check("after the limits of other kinds changed")

	s.SetLimits(map[Kind]int{KindDetail: 1})
	s.Submit([]Job{job})
	if e := collect(t, s, 1)[0]; e.Result.Status != domain.StatusSucceeded || ran.Load() != 1 {
		t.Fatalf("with a limit: result = %s %v, ran %d", e.Result.Status, e.Result.Error, ran.Load())
	}
}

// TestErrorAfterTimeoutKeepsItsMessage checks that a job that fails for
// another reason after its timeout, such as a local change that ran on
// until it was stopped, reports that error instead of the timeout.
func TestErrorAfterTimeoutKeepsItsMessage(t *testing.T) {
	s := NewScheduler(map[Kind]int{KindUpdate: 1})
	stopped := errors.New("stopped; the repository may be partly changed")
	job := Job{Kind: KindUpdate, Timeout: 10 * time.Millisecond, Run: func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return nil, stopped
	}}
	s.Submit([]Job{job})
	e := collect(t, s, 1)[0]
	if e.Result.Status != domain.StatusFailed || !errors.Is(e.Result.Error, stopped) || e.Result.Error.Error() != stopped.Error() {
		t.Fatalf("result = %s %v, want failed with %v", e.Result.Status, e.Result.Error, stopped)
	}
}

func TestFinishedJobFailureAfterCancelIsFailed(t *testing.T) {
	s := NewScheduler(map[Kind]int{KindUpdate: 1})
	realFailure := errors.New("untracked working tree files would be overwritten")
	started := make(chan struct{})
	job := Job{Kind: KindUpdate, Run: func(ctx context.Context) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, realFailure
	}}
	id := s.Submit([]Job{job})
	<-started
	s.Cancel(id)
	e := collect(t, s, 1)[0]
	if e.Result.Status != domain.StatusFailed || !errors.Is(e.Result.Error, realFailure) {
		t.Fatalf("result = %s %v, want failed with %v", e.Result.Status, e.Result.Error, realFailure)
	}
}

func TestQueueNeverBlocksProducers(t *testing.T) {
	q := newQueue()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 10000; i++ {
			q.Push(Event{JobID: i})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("producer blocked without a consumer")
	}
	if n := len(q.Next()); n != 10000 {
		t.Fatalf("got %d events", n)
	}
	q.Close()
	if q.Next() != nil {
		t.Fatal("Next must return nil after Close")
	}
}

func TestSubmitAfterCancelAllCancelsWithoutRunning(t *testing.T) {
	s := NewScheduler(map[Kind]int{KindInspect: 1})
	s.CancelAll()
	var ran atomic.Bool
	s.Submit([]Job{{Kind: KindInspect, Run: func(context.Context) (any, error) {
		ran.Store(true)
		return nil, nil
	}}})
	ev := collect(t, s, 1)
	if ev[0].Result.Status != domain.StatusCancelled || ran.Load() {
		t.Fatalf("status = %s, ran = %v", ev[0].Result.Status, ran.Load())
	}
}

// TestSubmitConcurrentWithCancelAll runs Submit while CancelAll waits for the
// jobs; the race detector reports a WaitGroup that is added to during Wait.
func TestSubmitConcurrentWithCancelAll(t *testing.T) {
	for i := 0; i < 50; i++ {
		s := NewScheduler(map[Kind]int{KindInspect: 2})
		done := make(chan struct{})
		go func() {
			s.CancelAll()
			close(done)
		}()
		s.Submit([]Job{{Kind: KindInspect, Run: func(ctx context.Context) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}})
		<-done
		s.CancelAll()
		if ev := collect(t, s, 1); ev[0].Result.Status != domain.StatusCancelled {
			t.Fatalf("status = %s", ev[0].Result.Status)
		}
	}
}
