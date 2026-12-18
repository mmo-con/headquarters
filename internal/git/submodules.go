package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// maxSubmoduleDepth bounds the nesting of submodules that the inspection
// follows.
const maxSubmoduleDepth = 8

// status runs git status in root with the clean filters of cfg disabled.
// git status would run the status of every submodule with the
// configuration of the submodule, including its clean filters, whose names
// are unknown here. It therefore ignores changes in the worktrees of
// submodules, and every submodule that .gitmodules lists is inspected the
// same way on its own, with its own filters disabled; its changes count as
// git status would count them (ADR 0082). In a partial clone that lacks an
// object, a rename counts as an added and a deleted file: only the search
// for renames needs the content of files of HEAD (ADR 0012).
func (c *Client) status(ctx context.Context, root string, cfg repositoryConfig, untracked domain.UntrackedMode, depth int) (Status, error) {
	args, err := disableFilters(cfg.filters)
	if err != nil {
		return Status{}, err
	}
	args = append(args, "status", "--porcelain=v2", "--branch", "--show-stash", "-z",
		"--untracked-files="+string(untracked), "--ignore-submodules=dirty")
	res, err := c.run.run(ctx, root, true, args...)
	if err != nil && ctx.Err() == nil {
		// The error of this read is ignored, because the one of git status
		// tells more.
		if partial, _ := c.partialClone(ctx, root); partial {
			res, err = c.run.run(ctx, root, true, append(args, "--no-renames")...)
		}
	}
	if err != nil {
		return Status{}, err
	}
	st, err := parseStatus(res.stdout, untracked != domain.UntrackedNo)
	if err != nil {
		return Status{}, err
	}
	subs, err := c.readGitmodules(ctx, root)
	if err != nil {
		return Status{}, err
	}
	for _, sub := range subs {
		ignore := sub.ignore
		if v, ok := cfg.ignore[sub.name]; ok {
			ignore = v
		}
		if ignore == "" {
			ignore = cfg.ignoreDefault
		}
		switch strings.ToLower(ignore) {
		case "all":
			st.forgetSubmodule(sub.path)
			continue
		case "dirty":
			continue
		}
		dir, ok := submoduleWorktree(root, sub.path)
		if !ok {
			continue
		}
		if depth >= maxSubmoduleDepth {
			return Status{}, fmt.Errorf("submodule %s is nested too deeply", sub.path)
		}
		// Like git status, untracked files of a submodule count only if
		// untracked files are read.
		mode := domain.UntrackedNormal
		if untracked == domain.UntrackedNo || strings.EqualFold(ignore, "untracked") {
			mode = domain.UntrackedNo
		}
		subCfg, err := c.submoduleConfig(ctx, dir)
		if err != nil {
			return Status{}, fmt.Errorf("submodule %s: %w", sub.path, err)
		}
		subSt, err := c.status(ctx, dir, subCfg, mode, depth+1)
		if err != nil {
			return Status{}, fmt.Errorf("submodule %s: %w", sub.path, err)
		}
		w := subSt.Worktree
		if w.HasTrackedChanges() || (mode != domain.UntrackedNo && w.Untracked > 0) {
			st.changedSubmodule(sub.path)
		}
	}
	return st, nil
}

// gitmodule is a submodule that .gitmodules lists.
type gitmodule struct{ name, path, ignore string }

// readGitmodules reads the submodules that .gitmodules in the worktree root
// lists, in the order of the file. Without the file, it starts no process;
// like Git, it ignores a .gitmodules that is a symbolic link.
func (c *Client) readGitmodules(ctx context.Context, root string) ([]gitmodule, error) {
	fi, err := os.Lstat(filepath.Join(root, ".gitmodules"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular():
		return nil, nil
	}
	// All entries rather than --get-regexp: how a regular expression treats
	// bytes that are invalid in the locale depends on the C library, and a
	// submodule that is not found is lost, since git status ignores the
	// worktrees of submodules (ADR 0082).
	res, err := c.run.run(ctx, root, true, "config", "-z", "--file", ".gitmodules", "--list")
	if err != nil {
		return nil, fmt.Errorf("reading .gitmodules failed: %w", err)
	}
	var subs []gitmodule
	index := map[string]int{}
	for _, entry := range strings.Split(string(res.stdout), "\x00") {
		key, value, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		// Git rejects an empty name, and a key without one is no submodule.
		section, name, variable := splitConfigKey(key)
		if section != "submodule" || name == "" || variable != "path" && variable != "ignore" {
			continue
		}
		i, seen := index[name]
		if !seen {
			i = len(subs)
			index[name] = i
			subs = append(subs, gitmodule{name: name})
		}
		switch variable {
		case "path":
			subs[i].path = value
		case "ignore":
			subs[i].ignore = value
		}
	}
	return subs, nil
}

// submoduleWorktree returns the directory of the submodule at path below
// root if it is checked out. A path that leaves root, also through a
// symbolic link, or that is root itself is not followed.
func submoduleWorktree(root, path string) (string, bool) {
	if path == "" || !filepath.IsLocal(filepath.FromSlash(path)) {
		return "", false
	}
	dir := filepath.Join(root, filepath.FromSlash(path))
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return "", false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(realRoot, realDir)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", false
	}
	return dir, true
}

// configWords are the words without which a configuration file defines no
// filter, includes no other file, and sets no ignore setting of submodules:
// section names are case-insensitive and contain no escapes.
var configWords = []string{"filter", "include", "submodule", "diff"}

// submoduleConfig reads the configuration of the submodule in dir that the
// inspection needs. Configuration files that contain none of configWords
// are read without a process; otherwise, or if they cannot be found, Git
// reads the configuration.
func (c *Client) submoduleConfig(ctx context.Context, dir string) (repositoryConfig, error) {
	if files, ok := submoduleConfigFiles(dir); ok && !containsConfigWords(files) {
		return repositoryConfig{}, nil
	}
	return c.readInspectConfig(ctx, dir)
}

// submoduleConfigFiles returns the configuration file of the repository
// whose worktree is dir and its worktree configuration file, which may not
// exist. A .git file names the Git directory, and a commondir file in it the
// common Git directory of a linked worktree.
func submoduleConfigFiles(dir string) ([]string, bool) {
	gitDir := filepath.Join(dir, ".git")
	fi, err := os.Lstat(gitDir)
	switch {
	case err != nil:
		return nil, false
	case fi.Mode().IsRegular():
		data, err := os.ReadFile(gitDir)
		if err != nil {
			return nil, false
		}
		path, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), "gitdir: ")
		if !ok {
			return nil, false
		}
		gitDir = resolveFrom(dir, path)
	case !fi.IsDir():
		return nil, false
	}
	common := gitDir
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	switch {
	case err == nil:
		common = resolveFrom(gitDir, strings.TrimRight(string(data), "\r\n"))
	case !errors.Is(err, fs.ErrNotExist):
		return nil, false
	}
	return []string{filepath.Join(common, "config"), filepath.Join(gitDir, "config.worktree")}, true
}

func resolveFrom(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// containsConfigWords reports whether any of files contains one of
// configWords, or whether a file other than a missing worktree
// configuration cannot be read.
func containsConfigWords(files []string) bool {
	for i, f := range files {
		data, err := os.ReadFile(f)
		switch {
		case err == nil:
		case i > 0 && errors.Is(err, fs.ErrNotExist):
			continue
		default:
			return true
		}
		text := strings.ToLower(string(data))
		for _, w := range configWords {
			if strings.Contains(text, w) {
				return true
			}
		}
	}
	return false
}
