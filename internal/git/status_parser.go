package git

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/mmo-con/headquarters/internal/domain"
)

// Status is the parsed output of "git status --porcelain=v2 --branch -z".
type Status struct {
	Head     domain.HeadState
	Upstream domain.UpstreamState
	Worktree domain.WorktreeState
	// Stashes is the "# stash" header, which Git prints with --show-stash
	// only if there are stash entries.
	Stashes int
	// submodules are the records of submodules by path, so that the
	// inspection can apply what it reads about each submodule.
	submodules map[string]submoduleRecord
}

// submoduleRecord is the change of a submodule that git status reported.
type submoduleRecord struct {
	xy string
	// commitOnly is set if the only change is the checked-out commit.
	commitOnly bool
}

// forgetSubmodule removes the worktree counts of the submodule at path, for
// a submodule whose changes are ignored. Like git status, it keeps a staged
// change, which the ignore settings do not hide.
func (st *Status) forgetSubmodule(path string) {
	rec, ok := st.submodules[path]
	if !ok || len(rec.xy) != 2 {
		return
	}
	countChangeBy(&st.Worktree, "."+rec.xy[1:], -1)
	if rec.commitOnly {
		st.Worktree.SubmoduleCommits--
	}
	delete(st.submodules, path)
}

// changedSubmodule counts the submodule at path as modified, for a
// submodule with changes in its worktree, as git status does without
// --ignore-submodules=dirty.
func (st *Status) changedSubmodule(path string) {
	rec, ok := st.submodules[path]
	switch {
	case !ok || len(rec.xy) != 2 || rec.xy[1] != 'M':
		st.Worktree.Modified++
	case rec.commitOnly:
		st.Worktree.SubmoduleCommits--
	}
}

// ParseStatus parses NUL-delimited porcelain v2 output. Unknown header lines
// are ignored as required by Git's documentation; unknown entry types are a
// compatibility error.
func ParseStatus(out []byte, untrackedChecked bool) (Status, error) {
	var st Status
	st.Worktree.UntrackedChecked = untrackedChecked
	hasAB := false
	records := bytes.Split(out, []byte{0})
	for i := 0; i < len(records); i++ {
		rec := string(records[i])
		if rec == "" {
			continue
		}
		switch rec[0] {
		case '#':
			if err := parseHeader(rec, &st, &hasAB); err != nil {
				return Status{}, err
			}
		case '1':
			xy, err := field(rec, 1)
			if err != nil {
				return Status{}, err
			}
			sub, err := field(rec, 2)
			if err != nil {
				return Status{}, err
			}
			countChange(&st.Worktree, xy)
			// A submodule whose only change is its checked-out commit.
			commitOnly := xy == ".M" && sub == "SC.."
			if commitOnly {
				st.Worktree.SubmoduleCommits++
			}
			if strings.HasPrefix(sub, "S") {
				path, err := rest(rec, 8)
				if err != nil {
					return Status{}, err
				}
				if st.submodules == nil {
					st.submodules = map[string]submoduleRecord{}
				}
				st.submodules[path] = submoduleRecord{xy: xy, commitOnly: commitOnly}
			}
		case '2':
			xy, err := field(rec, 1)
			if err != nil {
				return Status{}, err
			}
			countChange(&st.Worktree, xy)
			st.Worktree.Renamed++
			i++ // the original path follows as a separate record
		case 'u':
			st.Worktree.Conflicts++
		case '?':
			st.Worktree.Untracked++
		case '!':
		default:
			return Status{}, fmt.Errorf("unsupported git status record type %q", rec[:1])
		}
	}
	if st.Upstream.Configured && !hasAB {
		st.Upstream.Gone = true
	}
	return st, nil
}

func parseHeader(rec string, st *Status, hasAB *bool) error {
	key, value, _ := strings.Cut(strings.TrimPrefix(rec, "# "), " ")
	switch key {
	case "branch.oid":
		if value == "(initial)" {
			st.Head.Unborn = true
		} else {
			st.Head.CommitID = value
		}
	case "branch.head":
		if value == "(detached)" {
			st.Head.Detached = true
		} else {
			st.Head.Branch = value
		}
	case "branch.upstream":
		st.Upstream.Configured = true
		st.Upstream.Ref = value
	case "branch.ab":
		*hasAB = true
		var a, b int
		parts := strings.Fields(value)
		if len(parts) != 2 || !strings.HasPrefix(parts[0], "+") || !strings.HasPrefix(parts[1], "-") {
			return fmt.Errorf("malformed branch.ab header %q", value)
		}
		var err error
		if a, err = strconv.Atoi(parts[0][1:]); err != nil {
			return fmt.Errorf("malformed branch.ab header %q", value)
		}
		if b, err = strconv.Atoi(parts[1][1:]); err != nil {
			return fmt.Errorf("malformed branch.ab header %q", value)
		}
		st.Upstream.Ahead, st.Upstream.Behind = a, b
	case "stash":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("malformed stash header %q", value)
		}
		st.Stashes = n
	}
	return nil
}

func field(rec string, n int) (string, error) {
	parts := strings.SplitN(rec, " ", n+2)
	if len(parts) <= n {
		return "", fmt.Errorf("malformed git status record %q", rec)
	}
	return parts[n], nil
}

// rest returns the record after its first n fields, such as a path,
// which may contain spaces.
func rest(rec string, n int) (string, error) {
	parts := strings.SplitN(rec, " ", n+1)
	if len(parts) <= n {
		return "", fmt.Errorf("malformed git status record %q", rec)
	}
	return parts[n], nil
}

func countChange(w *domain.WorktreeState, xy string) { countChangeBy(w, xy, 1) }

func countChangeBy(w *domain.WorktreeState, xy string, n int) {
	if len(xy) != 2 {
		return
	}
	x, y := xy[0], xy[1]
	if x != '.' {
		w.Staged += n
	}
	switch y {
	case 'M', 'T', 'A':
		// A is a file added with git add -N: in the index, without content.
		w.Modified += n
	case 'D':
		w.Deleted += n
	}
}
