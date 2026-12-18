package inventory

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
)

// stalled returns a discovery that blocks for the roots in slow like a
// stat on an unreachable mount, regardless of its context, and finds
// root/repo in the others. The blocked calls end with the test.
func stalled(t *testing.T, slow ...string) discoverFunc {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	return func(_ context.Context, d config.Discovery) ([]string, []string) {
		for _, s := range slow {
			if d.Root == s {
				<-release
				return nil, nil
			}
		}
		return []string{d.Root + "/repo"}, nil
	}
}

func flatten(results []discoveryRootResult) (paths, warnings []string) {
	for _, r := range results {
		paths = append(paths, r.paths...)
		warnings = append(warnings, r.warnings...)
	}
	return paths, warnings
}

func TestDiscoverRootsReturnsFastRootAndWarnsForStall(t *testing.T) {
	roots := []config.Discovery{{Root: "/slow"}, {Root: "/fast"}}
	start := time.Now()
	paths, warnings := flatten(discoverRootResults(context.Background(), roots, 20*time.Millisecond, stalled(t, "/slow")))
	if time.Since(start) > time.Second {
		t.Fatal("stalled discovery blocked the inventory")
	}
	if len(paths) != 1 || paths[0] != "/fast/repo" {
		t.Fatalf("paths = %v, want fast repository", paths)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "discovery root /slow did not respond") {
		t.Fatalf("warnings = %v, want slow-root timeout warning", warnings)
	}
}

// TestStalledRootsShareOneDeadline checks that every root has the same
// deadline: three stalled roots take about one limit, not three.
func TestStalledRootsShareOneDeadline(t *testing.T) {
	const timeout = 50 * time.Millisecond // limit 500 ms
	roots := []config.Discovery{{Root: "/a"}, {Root: "/b"}, {Root: "/c"}}
	start := time.Now()
	_, warnings := flatten(discoverRootResults(context.Background(), roots, timeout, stalled(t, "/a", "/b", "/c")))
	if elapsed := time.Since(start); elapsed > 2*discoveryLimit(timeout) {
		t.Fatalf("three stalled roots took %v, want about one limit of %v", elapsed, discoveryLimit(timeout))
	}
	if len(warnings) != 3 {
		t.Fatalf("warnings = %v, want one per stalled root", warnings)
	}
}

// TestStoppedRootKeepsItsRepositories checks that a walk that stops at the
// deadline keeps what it found and warns that it may be incomplete.
func TestStoppedRootKeepsItsRepositories(t *testing.T) {
	roots := []config.Discovery{{Root: "/big"}}
	walk := func(ctx context.Context, d config.Discovery) ([]string, []string) {
		<-ctx.Done()
		return []string{"/big/a"}, nil
	}
	paths, warnings := flatten(discoverRootResults(context.Background(), roots, 20*time.Millisecond, walk))
	if len(paths) != 1 || paths[0] != "/big/a" {
		t.Fatalf("paths = %v, want the repositories found before the deadline", paths)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "may be incomplete") {
		t.Fatalf("warnings = %v, want an incomplete warning", warnings)
	}
}

// TestDiscoverRootsReturnsOnCancellation checks that a cancellation ends the
// wait for a stalled root at once, not at the deadline, as with Ctrl+C in
// headquarters status.
func TestDiscoverRootsReturnsOnCancellation(t *testing.T) {
	roots := []config.Discovery{{Root: "/slow"}, {Root: "/fast"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan []string, 1)
	go func() {
		_, warnings := flatten(discoverRootResults(ctx, roots, time.Hour, stalled(t, "/slow")))
		done <- warnings
	}()
	select {
	case warnings := <-done:
		if len(warnings) != 0 {
			t.Errorf("warnings = %v, want none after a cancellation", warnings)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a cancellation did not end the wait for the stalled root")
	}
}

// TestCancelledDiscoveryDoesNotWarnAboutTheDeadline checks that a walk that
// stops because the caller cancelled is not reported as stopped at the
// deadline.
func TestCancelledDiscoveryDoesNotWarnAboutTheDeadline(t *testing.T) {
	roots := []config.Discovery{{Root: "/big"}}
	walk := func(ctx context.Context, d config.Discovery) ([]string, []string) {
		<-ctx.Done()
		return []string{"/big/a"}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, warnings := flatten(discoverRootResults(ctx, roots, time.Hour, walk)); len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none after a cancellation", warnings)
	}
}
