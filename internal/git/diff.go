package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// FileDiff reads the diff of the changed entry ch against HEAD for the box
// of a focused change (ADR 0104). It runs no external diff, textconv
// driver, or pager of the repository configuration; clean filters run,
// because the user chose the repository by entering its panel. An
// untracked file, and a file of an unborn HEAD, is compared with the null
// device; a file of an unborn HEAD that is gone from the worktree shows its
// staged content. In a partial clone it never fetches objects from the
// promisor remote, which readBlobs sees to.
func (c *Client) FileDiff(ctx context.Context, loc domain.Location, ch domain.Change, unborn bool) (domain.Diff, error) {
	if strings.HasSuffix(ch.Path, "/") {
		return domain.Diff{Unread: "untracked directory; the Git client lists its files"}, nil
	}
	dir := loc.WorktreeRoot
	noIndex := ch.Index == '?' || unborn && ch.Worktree != 'D'
	// A file name such as :(top)x would otherwise be read as pathspec magic.
	// diff.suppressBlankEmpty of the repository would drop the space of a
	// blank context line, which the line numbers count. With diff.submodule
	// set to diff, Git would run git diff in a submodule without
	// --no-ext-diff.
	args := []string{"-c", "diff.suppressBlankEmpty=false", "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff",
		"--no-textconv", "--submodule=short"}
	switch {
	case unborn && !noIndex:
		// Without HEAD, --cached compares the index with the empty tree.
		args = append(args, "--cached", "--", ch.Path)
	case noIndex && ch.Path == "-":
		// With --no-index, - is standard input even after --.
		args = append(args, "--no-index", "--", os.DevNull, "./-")
	case noIndex:
		args = append(args, "--no-index", "--", os.DevNull, ch.Path)
	case ch.OrigPath != "":
		// With the new path alone, Git shows the whole file as added.
		args = append(args, "-M", "HEAD", "--", ch.OrigPath, ch.Path)
	default:
		args = append(args, "HEAD", "--", ch.Path)
	}
	target, linked := "", false
	res, unread, err := c.readBlobs(ctx, dir, "diff", func() (result, error) {
		if noIndex {
			// git diff --no-index cannot read a symbolic link to a directory.
			// The link is checked here, so that a partial clone whose diffs
			// are not read is still named first.
			if target, linked = directoryLink(filepath.Join(dir, ch.Path)); linked {
				return result{}, nil
			}
		}
		res, err := c.run.readWith(ctx, dir, runOptions{maxStdout: domain.MaxDiffBytes}, args...)
		// With --no-index, exit status 1 means that the files differ, or an
		// error, after which nothing was written.
		if noIndex && res.exitCode == 1 && len(res.stdout) > 0 {
			err = nil
		}
		return res, err
	})
	switch {
	case err != nil:
		return domain.Diff{}, fmt.Errorf("reading the diff failed: %w", err)
	case unread != "":
		return domain.Diff{Unread: unread}, nil
	case linked:
		return domain.Diff{Unread: "symbolic link to " + target}, nil
	}
	return parseDiff(res.stdout, res.truncated), nil
}

// directoryLink reports whether path is a symbolic link to a directory, and
// its target.
func directoryLink(path string) (target string, ok bool) {
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	if di, err := os.Stat(path); err != nil || !di.IsDir() {
		return "", false
	}
	// A link that cannot be read anymore is named without its target.
	target, _ = os.Readlink(path)
	return target, true
}

// CommitDiff reads the diff of a commit for its box (ADR 0104), cut like
// the diff of a file. Like CommitDetails, it compares a merge with its
// first parent and a root commit with the empty tree, and diff-tree starts
// no pager, external diff, or textconv driver of the repository
// configuration; it reads no file of the worktree, so no clean filter runs
// either. core.quotePath is off, so that the bytes of a file name reach
// Printable instead of octal escapes. In a partial clone it never fetches
// objects from the promisor remote, as FileDiff.
func (c *Client) CommitDiff(ctx context.Context, loc domain.Location, commit string) (domain.Diff, error) {
	if !isObjectID(commit) {
		return domain.Diff{}, fmt.Errorf("reading the diff failed: invalid commit ID")
	}
	dir := loc.WorktreeRoot
	res, unread, err := c.readBlobs(ctx, dir, "diff", func() (result, error) {
		return c.run.readWith(ctx, dir, runOptions{maxStdout: domain.MaxDiffBytes},
			"-c", "diff.suppressBlankEmpty=false", "-c", "core.quotePath=false", "diff-tree", "-p", "-r", "--root", "-M",
			"--no-commit-id", "--diff-merges=first-parent", "--no-color", "--no-ext-diff", "--no-textconv", commit, "--")
	})
	switch {
	case err != nil:
		return domain.Diff{}, fmt.Errorf("reading the diff failed: %w", err)
	case unread != "":
		return domain.Diff{Unread: unread}, nil
	}
	return parseDiff(res.stdout, res.truncated), nil
}

// parseDiff splits a diff into lines, cut at domain.MaxDiffLines; cut
// reports that the output was cut at domain.MaxDiffBytes, which also drops
// its incomplete last line.
func parseDiff(out []byte, cut bool) domain.Diff {
	text := string(out)
	if cut {
		text = text[:strings.LastIndexByte(text, '\n')+1]
	}
	var d domain.Diff
	if text != "" {
		d.Lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	for _, l := range d.Lines {
		if strings.HasPrefix(l, "Binary files ") && strings.HasSuffix(l, " differ") {
			d.Binary = true
		}
	}
	if len(d.Lines) > domain.MaxDiffLines {
		d.Lines, cut = d.Lines[:domain.MaxDiffLines], true
	}
	d.Truncated = cut
	return d
}
