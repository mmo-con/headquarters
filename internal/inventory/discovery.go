package inventory

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"syscall"

	"github.com/mmo-con/headquarters/internal/config"
)

type fileKey struct{ dev, ino uint64 }

func keyOf(fi os.FileInfo) (fileKey, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fileKey{}, false
	}
	return fileKey{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true
}

// Discover walks a discovery root and returns the absolute paths of all
// directories that contain a .git entry and pass the include and exclude
// patterns. Excluded directories are pruned, and the walk never descends into
// a repository. A symbolic link to one of the directories above it is a loop
// and is not followed; any other directory is read on every path that
// reaches it, since a link that reaches it first may be too deep or not
// match include. A repository reached on several paths is returned once.
func Discover(ctx context.Context, d config.Discovery) (candidates []string, warnings []string) {
	info, err := os.Stat(d.Root)
	if err != nil {
		return nil, []string{fmt.Sprintf("discovery root %s: %v", d.Root, err)}
	}
	if !info.IsDir() {
		return nil, []string{fmt.Sprintf("discovery root %s is not a directory", d.Root)}
	}
	m := matcher{include: d.Include, exclude: d.Exclude}
	// ancestors holds the directories of the current path, the root
	// included.
	ancestors := map[fileKey]bool{}
	if k, ok := keyOf(info); ok {
		ancestors[k] = true
	}
	found := map[fileKey]bool{}
	if isRepo, err := hasGitEntry(d.Root); err != nil {
		return nil, []string{fmt.Sprintf("discovery: %v", err)}
	} else if isRepo {
		return []string{d.Root}, nil
	}

	var walk func(dir, rel string, depth int)
	walk = func(dir, rel string, depth int) {
		if ctx.Err() != nil {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("discovery: %v", err))
			return
		}
		for _, e := range entries {
			name := e.Name()
			if name == ".git" {
				continue
			}
			full := filepath.Join(dir, name)
			childRel := name
			if rel != "" {
				childRel = path.Join(rel, name)
			}
			isDir := e.IsDir()
			if e.Type()&fs.ModeSymlink != 0 {
				if !d.FollowSymlinks {
					continue
				}
				fi, err := os.Stat(full)
				if err != nil || !fi.IsDir() {
					continue
				}
				isDir = true
			}
			if !isDir {
				continue
			}
			if m.excluded(childRel) {
				continue
			}
			k, ok := fileKey{}, false
			if fi, err := os.Stat(full); err == nil {
				k, ok = keyOf(fi)
			}
			isRepo, err := hasGitEntry(full)
			if err != nil {
				// The directory may be a repository; it is neither left out
				// silently nor read (ADR 0002).
				warnings = append(warnings, fmt.Sprintf("discovery: %v", err))
				continue
			}
			if isRepo {
				if m.included(childRel) && !(ok && found[k]) {
					candidates = append(candidates, full)
					if ok {
						found[k] = true
					}
				}
				continue
			}
			if depth+1 >= d.MaxDepth {
				continue
			}
			if ok {
				if ancestors[k] {
					continue
				}
				ancestors[k] = true
			}
			walk(full, childRel, depth+1)
			if ok {
				delete(ancestors, k)
			}
		}
	}
	walk(d.Root, "", 0)
	return candidates, warnings
}

// hasGitEntry reports whether dir contains a .git entry. An error other than
// a missing entry is returned, so that it is not taken for none.
func hasGitEntry(dir string) (bool, error) {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
