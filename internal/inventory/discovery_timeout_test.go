package inventory

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
)

func TestDiscoverRootsReturnsFastRootAndWarnsForStall(t *testing.T) {
	roots := []config.Discovery{{Root: "/slow"}, {Root: "/fast"}}
	discover := func(ctx context.Context, d config.Discovery) ([]string, []string) {
		if d.Root == "/slow" {
			<-ctx.Done()
			return nil, nil
		}
		return []string{"/fast/repo"}, nil
	}
	start := time.Now()
	paths, warnings := discoverRoots(context.Background(), roots, 20*time.Millisecond, discover)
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
