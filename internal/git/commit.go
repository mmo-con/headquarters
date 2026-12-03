package git

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// CommitDetails reads the message, refs, and changed files of one commit
// with one Git process. diff-tree is plumbing: it starts no pager, external
// diff, or textconv driver of the repository configuration (ADR 0021). A
// merge is compared with its first parent, a root commit with the empty
// tree; --always keeps the header of a commit without changes.
func (c *Client) CommitDetails(ctx context.Context, loc domain.Location, commit string) (domain.CommitDetails, error) {
	if !isObjectID(commit) {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: invalid commit ID")
	}
	res, err := c.run.run(ctx, loc.WorktreeRoot, true, "diff-tree", "-z", "-r", "--root", "-M", "--numstat", "--always",
		"--diff-merges=first-parent", "--no-color", "--no-ext-diff", "--no-textconv",
		"--format=%H%x00%P%x00%an%x00%ct%x00%D%x00%B%x00", commit, "--")
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: %w", err)
	}
	d, err := parseCommitDetails(res.stdout)
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: %w", err)
	}
	return d, nil
}

// parseCommitDetails parses the NUL-separated header fields of
// CommitDetails, followed by --numstat -z records: "added\tdeleted\tpath",
// or "added\tdeleted\t" with the old and the new path as the next fields
// for a rename. Binary files have "-" as counts.
func parseCommitDetails(out []byte) (domain.CommitDetails, error) {
	fields := bytes.SplitN(out, []byte{0}, 7)
	if len(fields) < 7 {
		return domain.CommitDetails{}, fmt.Errorf("unexpected output of git diff-tree")
	}
	ct, err := strconv.ParseInt(string(fields[3]), 10, 64)
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("invalid commit time %q", fields[3])
	}
	d := domain.CommitDetails{
		ID:      string(fields[0]),
		Parents: len(strings.Fields(string(fields[1]))),
		Author:  string(fields[2]),
		Time:    time.Unix(ct, 0),
		Refs:    string(fields[4]),
		Message: strings.TrimRight(string(fields[5]), "\n"),
	}
	records := strings.Split(strings.TrimLeft(string(fields[6]), "\x00\n"), "\x00")
	for i := 0; i < len(records); i++ {
		counts := strings.SplitN(records[i], "\t", 3)
		if len(counts) != 3 {
			continue
		}
		f := domain.FileChange{Path: counts[2]}
		if f.Path == "" {
			if i+2 >= len(records) {
				return domain.CommitDetails{}, fmt.Errorf("incomplete rename in the output of git diff-tree")
			}
			f.Path = records[i+2]
			i += 2
		}
		if counts[0] == "-" {
			f.Binary = true
		} else {
			f.Added, _ = strconv.Atoi(counts[0])
			f.Deleted, _ = strconv.Atoi(counts[1])
			d.Added += f.Added
			d.Deleted += f.Deleted
		}
		d.Files = append(d.Files, f)
	}
	return d, nil
}

// ShowCommitCommand returns the default commit viewer for the terminal
// handover: git show with its statistic and patch. pager is set as
// pager.show, because that key of the repository configuration would take
// precedence over core.pager; GIT_PAGER of the environment still applies.
// A merge is shown against its first parent, as CommitDetails counts it.
// No external diff, textconv driver, or signature program runs.
func (c *Client) ShowCommitCommand(loc domain.Location, commit, pager string) *exec.Cmd {
	cmd := exec.Command(c.run.executable, "-C", loc.WorktreeRoot, "-c", "pager.show="+pager,
		"show", "--stat", "--patch", "--diff-merges=first-parent", "--no-ext-diff", "--no-textconv", "--no-show-signature", commit, "--")
	cmd.Dir = loc.WorktreeRoot
	cmd.Env = SanitizedEnvironment()
	return cmd
}
