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
// of a focused change (ADR 0066). It runs no external diff, textconv
// driver, or pager of the repository configuration; clean filters run,
// because the user chose the repository by entering its panel. An
// untracked file, and a file of an unborn HEAD, is compared with the null
// device; a file of an unborn HEAD that is gone from the worktree shows its
// staged content. In a partial clone it never fetches objects from the
// promisor remote: with GIT_NO_LAZY_FETCH (Git 2.44) a missing object fails
// the read, and older Git does not read the diff of a partial clone.
func (c *Client) FileDiff(ctx context.Context, loc domain.Location, ch domain.Change, unborn bool) (domain.Diff, error) {
	if strings.HasSuffix(ch.Path, "/") {
		return domain.Diff{Unread: "untracked directory; the Git client lists its files"}, nil
	}
	dir := loc.WorktreeRoot
	if !c.noLazyFetch {
		partial, err := c.partialClone(ctx, dir)
		if err != nil {
			return domain.Diff{}, fmt.Errorf("reading the diff failed: %w", err)
		}
		if partial {
			return domain.Diff{Unread: "diff not read in a partial clone; needs Git 2.44"}, nil
		}
	}
	noIndex := ch.Index == '?' || unborn && ch.Worktree != 'D'
	if noIndex {
		// git diff --no-index cannot read a symbolic link to a directory.
		p := filepath.Join(dir, ch.Path)
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if di, err := os.Stat(p); err == nil && di.IsDir() {
				target, _ := os.Readlink(p)
				return domain.Diff{Unread: "symbolic link to " + target}, nil
			}
		}
	}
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
	res, err := c.run.runWith(ctx, dir, true, runOptions{maxStdout: domain.MaxDiffBytes}, args...)
	// With --no-index, exit status 1 means that the files differ, or an
	// error, after which nothing was written.
	if err != nil && !(noIndex && res.exitCode == 1 && len(res.stdout) > 0) {
		if ctx.Err() == nil && c.noLazyFetch {
			if partial, _ := c.partialClone(ctx, dir); partial {
				return domain.Diff{Unread: "diff unavailable: objects missing from the partial clone"}, nil
			}
		}
		return domain.Diff{}, fmt.Errorf("reading the diff failed: %w", err)
	}
	return parseDiff(res.stdout, res.truncated), nil
}

// CommitDiff reads the diff of a commit for its box (ADR 0070), cut like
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
	if !c.noLazyFetch {
		partial, err := c.partialClone(ctx, dir)
		if err != nil {
			return domain.Diff{}, fmt.Errorf("reading the diff failed: %w", err)
		}
		if partial {
			return domain.Diff{Unread: "diff not read in a partial clone; needs Git 2.44"}, nil
		}
	}
	res, err := c.run.runWith(ctx, dir, true, runOptions{maxStdout: domain.MaxDiffBytes},
		"-c", "diff.suppressBlankEmpty=false", "-c", "core.quotePath=false", "diff-tree", "-p", "-r", "--root", "-M",
		"--no-commit-id", "--diff-merges=first-parent", "--no-color", "--no-ext-diff", "--no-textconv", commit, "--")
	if err != nil {
		if ctx.Err() == nil && c.noLazyFetch {
			if partial, _ := c.partialClone(ctx, dir); partial {
				return domain.Diff{Unread: "diff unavailable: objects missing from the partial clone"}, nil
			}
		}
		return domain.Diff{}, fmt.Errorf("reading the diff failed: %w", err)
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
