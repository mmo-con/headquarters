package git

import (
	"bytes"
	"fmt"
	"slices"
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
	// changes are all changed entries in the order of git status.
	changes []domain.Change
}

// changeList returns the changed entries for the inspection: conflicts
// first, so that the limit never hides one, the others in the order of
// git status.
func (st *Status) changeList() domain.ChangeList {
	var cl domain.ChangeList
	for _, conflict := range []bool{true, false} {
		for _, c := range st.changes {
			if c.Conflict != conflict {
				continue
			}
			if len(cl.Entries) == domain.MaxListedChanges {
				cl.More++
				continue
			}
			cl.Entries = append(cl.Entries, c)
		}
	}
	return cl
}

// changeIndex returns the index of the entry for path in st.changes, or -1.
func (st *Status) changeIndex(path string) int {
	return slices.IndexFunc(st.changes, func(c domain.Change) bool { return c.Path == path })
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
	if i := st.changeIndex(path); i >= 0 {
		if st.changes[i].Index == '.' {
			st.changes = slices.Delete(st.changes, i, i+1)
		} else {
			st.changes[i].Worktree = '.'
		}
	}
}

// changedSubmodule counts the submodule at path as modified, for a
// submodule with changes in its worktree, as git status does without
// --ignore-submodules=dirty.
func (st *Status) changedSubmodule(path string) {
	i := st.changeIndex(path)
	if i >= 0 && st.changes[i].Conflict {
		// git status reports an unmerged entry as a conflict only, without
		// a worktree letter or a count of its own (ADR 0082).
		return
	}
	rec, ok := st.submodules[path]
	switch {
	case !ok || len(rec.xy) != 2 || rec.xy[1] != 'M':
		st.Worktree.Modified++
	case rec.commitOnly:
		st.Worktree.SubmoduleCommits--
	}
	if i >= 0 {
		st.changes[i].Worktree = 'M'
		return
	}
	// git status did not report the submodule, because only its worktree
	// changed; it takes the place that git status without
	// --ignore-submodules=dirty gives it, among the tracked entries by path.
	at := slices.IndexFunc(st.changes, func(c domain.Change) bool { return c.Index == '?' || c.Path > path })
	if at < 0 {
		at = len(st.changes)
	}
	st.changes = slices.Insert(st.changes, at, domain.Change{Index: '.', Worktree: 'M', Path: path, Submodule: true})
}

// ParseStatus parses NUL-delimited porcelain v2 output. Unknown header lines
// are ignored as required by Git's documentation. Output that it does not
// fully understand is an error, so that the state stays unknown instead of
// looking clean: an unknown entry type, unknown status letters, an entry
// without its path, and missing branch headers (ADR 0081).
func ParseStatus(out []byte, untrackedChecked bool) (Status, error) {
	var st Status
	st.Worktree.UntrackedChecked = untrackedChecked
	var seen headers
	records := bytes.Split(out, []byte{0})
	for i := 0; i < len(records); i++ {
		rec := string(records[i])
		if rec == "" {
			continue
		}
		switch rec[0] {
		case '#':
			if err := parseHeader(rec, &st, &seen); err != nil {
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
			path, err := rest(rec, 8)
			if err != nil {
				return Status{}, err
			}
			if err := checkLetters(rec, xy); err != nil {
				return Status{}, err
			}
			countChange(&st.Worktree, xy)
			// A submodule whose only change is its checked-out commit.
			commitOnly := xy == ".M" && sub == "SC.."
			if commitOnly {
				st.Worktree.SubmoduleCommits++
			}
			submodule := strings.HasPrefix(sub, "S")
			st.addChange(xy, path, "", submodule, false)
			if submodule {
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
			sub, err := field(rec, 2)
			if err != nil {
				return Status{}, err
			}
			path, err := rest(rec, 9)
			if err != nil {
				return Status{}, err
			}
			if err := checkLetters(rec, xy); err != nil {
				return Status{}, err
			}
			// The original path follows as a separate record.
			i++
			if i >= len(records) || len(records[i]) == 0 {
				return Status{}, fmt.Errorf("git status record %q lacks the original path", rec)
			}
			orig := string(records[i])
			countChange(&st.Worktree, xy)
			st.Worktree.Renamed++
			st.addChange(xy, path, orig, strings.HasPrefix(sub, "S"), false)
		case 'u':
			xy, err := field(rec, 1)
			if err != nil {
				return Status{}, err
			}
			sub, err := field(rec, 2)
			if err != nil {
				return Status{}, err
			}
			path, err := rest(rec, 10)
			if err != nil {
				return Status{}, err
			}
			if !slices.Contains(conflictLetters, xy) {
				return Status{}, fmt.Errorf("unknown status letters in git status record %q", rec)
			}
			st.Worktree.Conflicts++
			st.addChange(xy, path, "", strings.HasPrefix(sub, "S"), true)
		case '?':
			path, err := rest(rec, 1)
			if err != nil {
				return Status{}, err
			}
			st.Worktree.Untracked++
			st.addChange("??", path, "", false, false)
		case '!':
		default:
			return Status{}, fmt.Errorf("unsupported git status record type %q", rec[:1])
		}
	}
	if !seen.oid || !seen.head {
		return Status{}, fmt.Errorf("git status output lacks the branch headers")
	}
	// Git writes no branch.ab header for a gone upstream, and none for a
	// branch without commits, which it compares with nothing.
	if st.Upstream.Configured && !seen.ab && !st.Head.Unborn {
		st.Upstream.Gone = true
	}
	return st, nil
}

// headers records which headers of git status were read.
type headers struct{ oid, head, ab bool }

// entryLetters are the status letters of ordinary and renamed entries, for
// the index and the worktree; '.' is unchanged.
const entryLetters = ".MTADRC"

// conflictLetters are the status letters of unmerged entries.
var conflictLetters = []string{"DD", "AU", "UD", "UA", "DU", "AA", "UU"}

// checkLetters rejects status letters of an ordinary or renamed entry that
// it does not know, since such an entry would be counted wrongly or not at
// all.
func checkLetters(rec, xy string) error {
	if len(xy) != 2 || !strings.Contains(entryLetters, xy[:1]) || !strings.Contains(entryLetters, xy[1:]) {
		return fmt.Errorf("unknown status letters in git status record %q", rec)
	}
	return nil
}

// addChange keeps a changed entry.
func (st *Status) addChange(xy, path, origPath string, submodule, conflict bool) {
	st.changes = append(st.changes, domain.Change{Index: xy[0], Worktree: xy[1], Path: path,
		OrigPath: origPath, Submodule: submodule, Conflict: conflict})
}

func parseHeader(rec string, st *Status, seen *headers) error {
	key, value, _ := strings.Cut(strings.TrimPrefix(rec, "# "), " ")
	switch key {
	case "branch.oid":
		seen.oid = true
		if value == "(initial)" {
			st.Head.Unborn = true
		} else {
			st.Head.CommitID = value
		}
	case "branch.head":
		seen.head = true
		if value == "(detached)" {
			st.Head.Detached = true
		} else {
			st.Head.Branch = value
		}
	case "branch.upstream":
		st.Upstream.Configured = true
		st.Upstream.Ref = value
	case "branch.ab":
		seen.ab = true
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

// rest returns the path of a record after its first n fields, which may
// contain spaces and is never empty.
func rest(rec string, n int) (string, error) {
	parts := strings.SplitN(rec, " ", n+1)
	if len(parts) <= n || parts[n] == "" {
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
