package git

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	"github.com/mmo-con/headquarters/internal/domain"
)

// StoreSize returns the size in bytes of the object store of loc with one
// Git process: loose objects, packs, and garbage in the object directory.
// Linked worktrees share the store of their repository, so they report the
// same size. Objects of alternates are not counted.
func (c *Client) StoreSize(ctx context.Context, loc domain.Location) (int64, error) {
	res, err := c.run.run(ctx, loc.WorktreeRoot, true, "count-objects", "-v")
	if err != nil {
		return 0, fmt.Errorf("reading the store size failed: %w", err)
	}
	size, err := parseCountObjects(res.stdout)
	if err != nil {
		return 0, fmt.Errorf("reading the store size failed: %w", err)
	}
	return size, nil
}

// countObjectsSizes are the fields of git count-objects -v that sum up to
// the size of the store, each in KiB.
var countObjectsSizes = []string{"size", "size-pack", "size-garbage"}

// parseCountObjects sums the sizes of the output of git count-objects -v
// in bytes. Every size field must be present.
func parseCountObjects(out []byte) (int64, error) {
	found := map[string]int64{}
	for _, line := range bytes.Split(out, []byte("\n")) {
		key, value, ok := bytes.Cut(line, []byte(": "))
		if !ok {
			continue
		}
		found[string(key)] = -1
		n, err := strconv.ParseInt(string(value), 10, 64)
		if err != nil || n < 0 {
			continue
		}
		found[string(key)] = n
	}
	var kib int64
	for _, key := range countObjectsSizes {
		n, ok := found[key]
		if !ok {
			return 0, fmt.Errorf("count-objects reported no %s", key)
		}
		if n < 0 {
			return 0, fmt.Errorf("count-objects reported an invalid %s", key)
		}
		kib += n
	}
	return kib * 1024, nil
}
