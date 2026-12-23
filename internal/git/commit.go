package git

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// CommitDetails reads the message, refs, and changed files of one commit
// with one Git process. diff-tree is plumbing: it starts no pager, external
// diff, or textconv driver of the repository configuration (ADR 0082). A
// merge is compared with its first parent, a root commit with the empty
// tree; --always keeps the header of a commit without changes. --abbrev
// shortens the parents as git log does; it shortens the object IDs of the
// raw records too, of which only the status is read.
//
// The line counts need the blobs of the commit, which a partial clone may
// lack; readBlobs keeps Git from fetching them. If they are not read, only
// the header and message are, and Unread gives the reason (ADR 0103).
func (c *Client) CommitDetails(ctx context.Context, loc domain.Location, commit string) (domain.CommitDetails, error) {
	if !isObjectID(commit) {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: invalid commit ID")
	}
	dir := loc.WorktreeRoot
	res, unread, err := c.readBlobs(ctx, dir, "changes", func() (result, error) {
		return c.run.read(ctx, dir, "diff-tree", "-z", "-r", "--root", "-M", "--raw", "--numstat", "--always", "--abbrev",
			"--diff-merges=first-parent", "--no-color", "--no-ext-diff", "--no-textconv",
			"--format="+commitHeaderFormat, commit, "--")
	})
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: %w", err)
	}
	if unread != "" {
		return c.commitHeader(ctx, dir, commit, unread)
	}
	d, err := parseCommitDetails(res.stdout)
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: %w", err)
	}
	return d, nil
}

// readBlobs runs read, a command that needs trees or blobs, which a partial
// clone may lack: Git would fetch them from the promisor remote and run its
// transport. With GIT_NO_LAZY_FETCH (Git 2.44), read fails instead, and
// older Git ignores the variable, so read does not run in a partial clone.
// In both cases unread says why what, such as "diff", was not read, and
// there is no result. The reads of a commit and of a diff go through
// readBlobs, since the protection needs both halves; the inspection and
// the containment check, which read blobs too, have guards of their own.
func (c *Client) readBlobs(ctx context.Context, dir, what string, read func() (result, error)) (res result, unread string, err error) {
	if !c.noLazyFetch {
		partial, err := c.partialClone(ctx, dir)
		if err != nil {
			return result{}, "", err
		}
		if partial {
			return result{}, what + " not read in a partial clone; needs Git 2.44", nil
		}
	}
	res, err = read()
	if err != nil && ctx.Err() == nil && c.noLazyFetch {
		// If the configuration cannot be read either, the error of read
		// stands.
		if partial, _ := c.partialClone(ctx, dir); partial {
			return result{}, what + " unavailable: objects missing from the partial clone", nil
		}
	}
	return res, "", err
}

// commitHeaderFormat lists the header fields of CommitDetails, each
// terminated by NUL.
const commitHeaderFormat = "%H%x00%p%x00%an%x00%ae%x00%at%x00%cn%x00%ce%x00%ct%x00%D%x00%B%x00"

// commitHeader reads the details of commit without its changes, which
// needs only the commit object, never a tree or blob.
func (c *Client) commitHeader(ctx context.Context, dir, commit, unread string) (domain.CommitDetails, error) {
	res, err := c.run.read(ctx, dir, "log", "-1", "--no-color", "--no-show-signature",
		"--format="+commitHeaderFormat, commit, "--")
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: %w", err)
	}
	d, err := parseCommitDetails(res.stdout)
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("reading the commit failed: %w", err)
	}
	d.Unread = unread
	return d, nil
}

// parseCommitDetails parses the NUL-separated header fields of
// CommitDetails, followed by --raw -z records, ":modes ids status" and the
// path, or both paths of a rename or copy, and then by --numstat -z
// records: "added\tdeleted\tpath",
// or "added\tdeleted\t" with the old and the new path as the next fields
// for a rename. Binary files have "-" as counts.
func parseCommitDetails(out []byte) (domain.CommitDetails, error) {
	fields := bytes.SplitN(out, []byte{0}, 11)
	if len(fields) < 11 {
		return domain.CommitDetails{}, fmt.Errorf("unexpected output of git diff-tree")
	}
	at, err := strconv.ParseInt(string(fields[4]), 10, 64)
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("invalid author time %q", fields[4])
	}
	ct, err := strconv.ParseInt(string(fields[7]), 10, 64)
	if err != nil {
		return domain.CommitDetails{}, fmt.Errorf("invalid commit time %q", fields[7])
	}
	d := domain.CommitDetails{
		ID:             string(fields[0]),
		Parents:        strings.Fields(string(fields[1])),
		Author:         string(fields[2]),
		AuthorEmail:    string(fields[3]),
		AuthorTime:     time.Unix(at, 0),
		Committer:      string(fields[5]),
		CommitterEmail: string(fields[6]),
		CommitTime:     time.Unix(ct, 0),
		Refs:           string(fields[8]),
		// The carriage returns of a message written with CRLF would otherwise
		// be shown as a replacement character at the end of each line.
		Message: strings.TrimRight(strings.ReplaceAll(string(fields[9]), "\r\n", "\n"), "\n"),
	}
	records := strings.Split(strings.TrimLeft(string(fields[10]), "\x00\n"), "\x00")
	// The raw records come first, in the order of the numstat records: a
	// record ending in the status, followed by the path, or by both paths
	// of a rename or copy. The numstat records start after them; their
	// paths may start with ":" as well.
	var status []string
	i := 0
	for ; i < len(records) && strings.HasPrefix(records[i], ":"); i++ {
		f := strings.Fields(records[i])
		if len(f) == 0 {
			return domain.CommitDetails{}, fmt.Errorf("invalid raw record %q in the output of git diff-tree", records[i])
		}
		letter := f[len(f)-1][:1]
		status = append(status, letter)
		if letter == "R" || letter == "C" {
			i++
		}
		i++
	}
	for ; i < len(records); i++ {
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
			added, err1 := strconv.Atoi(counts[0])
			deleted, err2 := strconv.Atoi(counts[1])
			if err1 != nil || err2 != nil {
				return domain.CommitDetails{}, fmt.Errorf("invalid line counts %q in the output of git diff-tree", records[i])
			}
			f.Added, f.Deleted = added, deleted
			d.Added += f.Added
			d.Deleted += f.Deleted
		}
		if n := len(d.Files); n < len(status) {
			f.Status = status[n]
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
	return c.showCommit(loc, commit, []string{"-c", "pager.show=" + pager})
}

// ShowPlainCommitCommand is ShowCommitCommand for a pager that draws the
// diff itself: it gets the commit without color, and it takes precedence
// over GIT_PAGER of the environment. It is set as pager.show too, since a
// pager.show = false of the configuration would turn off every pager.
func (c *Client) ShowPlainCommitCommand(loc domain.Location, commit, pager string) *exec.Cmd {
	cmd := c.showCommit(loc, commit, []string{"-c", "pager.show=" + pager}, "--no-color")
	cmd.Env = withOverrides(cmd.Env, map[string]string{"GIT_PAGER": pager})
	return cmd
}

// showCommit returns git show for the terminal handover, with the options
// global of Git itself and options of show.
func (c *Client) showCommit(loc domain.Location, commit string, global []string, options ...string) *exec.Cmd {
	args := slices.Concat([]string{"-C", loc.WorktreeRoot}, global,
		[]string{"show", "--stat", "--patch", "--diff-merges=first-parent", "--no-ext-diff", "--no-textconv", "--no-show-signature"},
		options, []string{commit, "--"})
	cmd := exec.Command(c.run.executable, args...)
	cmd.Dir = loc.WorktreeRoot
	cmd.Env = SanitizedEnvironmentIn(loc.WorktreeRoot)
	return cmd
}
