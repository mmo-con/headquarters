package git

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// RecentCommits returns up to n commits reachable from head, newest first,
// with one Git process. head is the commit ID that the inspection read, so
// that the commits match it even if HEAD moved since.
func (c *Client) RecentCommits(ctx context.Context, loc domain.Location, head string, n int) ([]domain.CommitSummary, error) {
	if !isObjectID(head) {
		return nil, fmt.Errorf("reading recent commits failed: invalid commit ID")
	}
	commits, err := c.log(ctx, loc, n, head)
	if err != nil {
		return nil, fmt.Errorf("reading recent commits failed: %w", err)
	}
	return commits, nil
}

// IncomingCommits returns up to n commits reachable from upstream but not
// from head, newest first: the commits a fast-forward from head to upstream
// would bring. Both are commit IDs, so only local objects are read.
func (c *Client) IncomingCommits(ctx context.Context, loc domain.Location, head, upstream string, n int) ([]domain.CommitSummary, error) {
	if !isObjectID(head) || !isObjectID(upstream) {
		return nil, fmt.Errorf("reading incoming commits failed: invalid commit ID")
	}
	commits, err := c.log(ctx, loc, n, upstream, "^"+head)
	if err != nil {
		return nil, fmt.Errorf("reading incoming commits failed: %w", err)
	}
	return commits, nil
}

// OutgoingCommits returns up to n commits reachable from head but not from
// upstream, newest first: the commits the upstream lacks. Both are commit
// IDs, so only local objects are read.
func (c *Client) OutgoingCommits(ctx context.Context, loc domain.Location, head, upstream string, n int) ([]domain.CommitSummary, error) {
	if !isObjectID(head) || !isObjectID(upstream) {
		return nil, fmt.Errorf("reading outgoing commits failed: invalid commit ID")
	}
	commits, err := c.log(ctx, loc, n, head, "^"+upstream)
	if err != nil {
		return nil, fmt.Errorf("reading outgoing commits failed: %w", err)
	}
	return commits, nil
}

// UnpublishedCommits returns up to n commits reachable from head but from no
// remote-tracking ref, newest first, and their total: the commits that no
// remote is known to have, for a branch without an existing upstream. Only
// local refs are read. One commit more than n is read, so that the total
// takes a second process only if there are more than n. If only that count
// fails, the commits are returned with the error and a total of -1, which
// stands for unknown, so that a slow count loses only the number.
func (c *Client) UnpublishedCommits(ctx context.Context, loc domain.Location, head string, n int) ([]domain.CommitSummary, int, error) {
	if !isObjectID(head) {
		return nil, 0, fmt.Errorf("reading unpublished commits failed: invalid commit ID")
	}
	n = max(n, 0)
	commits, err := c.log(ctx, loc, n+1, head, "--not", "--remotes")
	if err != nil {
		return nil, 0, fmt.Errorf("reading unpublished commits failed: %w", err)
	}
	if len(commits) <= n {
		return commits, len(commits), nil
	}
	commits = commits[:n]
	res, err := c.run.read(ctx, loc.WorktreeRoot, "rev-list", "--count", head, "--not", "--remotes", "--")
	if err != nil {
		return commits, -1, fmt.Errorf("counting unpublished commits failed: %w", err)
	}
	total, err := strconv.Atoi(strings.TrimSpace(string(res.stdout)))
	if err != nil {
		return commits, -1, fmt.Errorf("counting unpublished commits failed: %w", err)
	}
	return commits, total, nil
}

// log runs git log for revs with one Git process. Subjects and author names
// cannot contain a newline, so each commit is one line with NUL-separated
// fields.
func (c *Client) log(ctx context.Context, loc domain.Location, n int, revs ...string) ([]domain.CommitSummary, error) {
	if n < 1 {
		return nil, nil
	}
	args := append([]string{"log", "--max-count=" + strconv.Itoa(n), "--no-color",
		"--no-show-signature", "--format=" + commitFormat}, revs...)
	res, err := c.run.read(ctx, loc.WorktreeRoot, append(args, "--")...)
	if err != nil {
		return nil, err
	}
	var out []domain.CommitSummary
	for _, line := range strings.Split(strings.TrimSuffix(string(res.stdout), "\n"), "\n") {
		if line == "" {
			continue
		}
		commit, err := parseCommit([]byte(line))
		if err != nil {
			return nil, err
		}
		out = append(out, *commit)
	}
	return out, nil
}

// isObjectID reports whether s is a full hexadecimal object ID, which can
// be passed to Git without being taken for an option or a revision range.
func isObjectID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// checkBranchName refuses a name of a local branch that is empty or that
// Git would take for an option.
func checkBranchName(name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	return nil
}
