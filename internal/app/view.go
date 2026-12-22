package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
)

// Filter selects visible repositories.
type Filter struct {
	Text   string
	Family domain.FamilyID // empty means all families
	// Now is the time against which is:stale is evaluated; zero means the
	// current time.
	Now time.Time
	// LastResult is the latest fetch or update result of the repository,
	// or nil; is:error matches a failed one, like the health column.
	LastResult *domain.OperationResult
}

// stateInput is what the predicate of a state sees besides the repository:
// whether it is marked, whether its latest fetch or update failed, and the
// time against which a stale fetch is measured.
type stateInput struct {
	marked, lastFailed bool
	now                time.Time
}

// states binds the name of every state to its predicate, so that no name is
// valid for the filter or for a status check without one; an unknown state
// would match nothing and a check for it would always succeed. The filter
// prompt suggests the states in this order as far as they fit, so the
// states used most come first.
var states = []struct {
	name  string
	match func(r *domain.Repository, in stateInput) bool
}{
	{"dirty", func(r *domain.Repository, _ stateInput) bool { return r.Worktree.Valid && !r.Worktree.Value.Clean() }},
	{"clean", func(r *domain.Repository, _ stateInput) bool { return r.Worktree.Valid && r.Worktree.Value.Clean() }},
	{"behind", func(r *domain.Repository, _ stateInput) bool { return r.Upstream.Valid && r.Upstream.Value.Behind > 0 }},
	{"ahead", func(r *domain.Repository, _ stateInput) bool { return r.Upstream.Valid && r.Upstream.Value.Ahead > 0 }},
	{"diverged", func(r *domain.Repository, _ stateInput) bool { return r.Upstream.Valid && r.Upstream.Value.Diverged() }},
	{"noupstream", func(r *domain.Repository, _ stateInput) bool {
		// A detached HEAD has no branch that could have an upstream.
		u := r.Upstream
		return u.Valid && r.Head.Valid && !r.Head.Value.Detached && (!u.Value.Configured || u.Value.Gone)
	}},
	{"noremote", func(r *domain.Repository, _ stateInput) bool { return r.NoRemote() }},
	{"error", func(r *domain.Repository, in stateInput) bool {
		return in.lastFailed || r.EntryError != nil || r.Inspected.Err != nil
	}},
	{"unavailable", func(r *domain.Repository, _ stateInput) bool { return !r.IsAvailable() }},
	{"mismatch", func(r *domain.Repository, _ stateInput) bool { return r.RemoteMismatch() }},
	{stateMarked, func(_ *domain.Repository, in stateInput) bool { return in.marked }},
	{"branches", func(r *domain.Repository, _ stateInput) bool { return len(r.Branches.Value) > 0 }},
	{"unpublished", func(r *domain.Repository, _ stateInput) bool {
		return r.CheckedOutUnpublished() || r.UnpublishedBranches() > 0
	}},
	{"stashed", func(r *domain.Repository, _ stateInput) bool { return r.Stashes.Valid && r.Stashes.Value > 0 }},
	{"stale", func(r *domain.Repository, in stateInput) bool { return r.FetchStale(in.now) }},
	{"conflict", func(r *domain.Repository, _ stateInput) bool {
		return r.Worktree.Valid && r.Worktree.Value.Conflicts > 0
	}},
	{"operation", func(r *domain.Repository, _ stateInput) bool {
		return r.Operation.Valid && r.Operation.Value != domain.NoOperation
	}},
	{"detached", func(r *domain.Repository, _ stateInput) bool { return r.Head.Valid && r.Head.Value.Detached }},
	{"unknown", func(r *domain.Repository, _ stateInput) bool { return !known(r) }},
}

// stateMatch returns the predicate of the state name, or nil if there is no
// such state.
func stateMatch(name string) func(r *domain.Repository, in stateInput) bool {
	for _, s := range states {
		if s.name == name {
			return s.match
		}
	}
	return nil
}

// stateMarked is the state of a marked repository, which only a frontend
// with marks has.
const stateMarked = "marked"

// StateKeywords lists the supported "is:" filter tokens, in the order of
// states.
var StateKeywords = func() []string {
	out := make([]string, len(states))
	for i, s := range states {
		out[i] = statePrefix + s.name
	}
	return out
}()

const (
	statePrefix  = "is:"
	familyPrefix = "family:"
	branchPrefix = "branch:"
	pathPrefix   = "path:"
)

// Matches reports whether r passes the filter. Text tokens are combined with
// AND; "is:" tokens filter by state, "family:" tokens match the family name,
// "branch:" tokens match part of the checked-out branch, "path:" tokens
// match part of the path, and other tokens match part of the name, all
// case-insensitively.
func (f Filter) Matches(r *domain.Repository, marked bool) bool {
	return f.Compile().Matches(r, marked, f.LastResult != nil && f.LastResult.Status == domain.StatusFailed)
}

// CompiledFilter is a Filter whose text is split into its tokens once, so
// that matching many repositories, as every frame of the dashboard does,
// does not split it again for each of them. It ignores LastResult, which
// differs by repository.
type CompiledFilter struct {
	family domain.FamilyID
	now    time.Time
	tokens []filterToken
}

type tokenKind int

const (
	nameToken tokenKind = iota
	stateToken
	familyToken
	branchToken
	pathToken
)

// filterToken is a lowercase token of the filter text without its prefix.
// A state has its predicate instead, or none if the state is unknown, which
// matches nothing.
type filterToken struct {
	kind  tokenKind
	text  string
	state func(r *domain.Repository, in stateInput) bool
}

// Compile splits the text of f into its tokens; a zero Now becomes the
// current time.
func (f Filter) Compile() CompiledFilter {
	c := CompiledFilter{family: f.Family, now: f.Now}
	if c.now.IsZero() {
		c.now = time.Now()
	}
	for _, tok := range strings.Fields(strings.ToLower(f.Text)) {
		t := filterToken{kind: nameToken, text: tok}
		switch {
		case strings.HasPrefix(tok, statePrefix):
			t = filterToken{kind: stateToken, state: stateMatch(tok[len(statePrefix):])}
		case strings.HasPrefix(tok, familyPrefix):
			t = filterToken{kind: familyToken, text: tok[len(familyPrefix):]}
		case strings.HasPrefix(tok, branchPrefix):
			t = filterToken{kind: branchToken, text: tok[len(branchPrefix):]}
		case strings.HasPrefix(tok, pathPrefix):
			t = filterToken{kind: pathToken, text: tok[len(pathPrefix):]}
		}
		c.tokens = append(c.tokens, t)
	}
	return c
}

// Matches reports whether r passes the filter (see Filter.Matches);
// lastFailed reports whether the latest fetch or update of r failed.
func (c CompiledFilter) Matches(r *domain.Repository, marked, lastFailed bool) bool {
	if !c.mayMatch(r) {
		return false
	}
	for _, t := range c.tokens {
		var ok bool
		switch t.kind {
		case stateToken:
			ok = t.state != nil && t.state(r, stateInput{marked: marked, lastFailed: lastFailed, now: c.now})
		case branchToken:
			ok = t.text != "" && matchBranch(r.Head, t.text)
		default:
			continue // decided by mayMatch
		}
		if !ok {
			return false
		}
	}
	return true
}

// mayMatch reports whether r passes the tokens that the inventory decides:
// the family of the filter and the "family:", "path:", and name tokens. It
// passes the "is:" and "branch:" tokens, which need the inspected state, so
// an entry that it rejects fails Matches in every state; the status command
// therefore does not inspect it.
func (c CompiledFilter) mayMatch(r *domain.Repository) bool {
	if c.family != "" && r.Family != c.family {
		return false
	}
	for _, t := range c.tokens {
		var ok bool
		switch t.kind {
		case stateToken, branchToken:
			continue // decided by Matches
		case familyToken:
			ok = t.text != "" && inFamily(r, t.text)
		case pathToken:
			ok = t.text != "" && matchPath(r.Path, t.text)
		default:
			ok = strings.Contains(strings.ToLower(r.Name), t.text)
		}
		if !ok {
			return false
		}
	}
	return true
}

// matchPath reports whether path contains the lowercase part. A leading ~
// stands for the home directory, so that path:~/work matches as the detail
// panel shows the path; such a part matches only at the start of the path,
// and ~ alone only the home directory and the paths below it.
func matchPath(path, part string) bool {
	path = strings.ToLower(path)
	if part != "~" && !strings.HasPrefix(part, "~/") {
		return strings.Contains(path, part)
	}
	home := canonicalHome()
	if home == "" {
		// Without a home directory, ~ stands for nothing and matches no
		// path; that answers the token rather than being a failure.
		return false
	}
	prefix := strings.ToLower(home) + part[1:]
	if part == "~" {
		prefix += "/"
	}
	return strings.HasPrefix(path+"/", prefix)
}

// canonicalHomes caches the canonical form of each home directory seen, by
// its value, because the filter is evaluated for every repository on every
// redraw of the tree.
var canonicalHomes sync.Map

// canonicalHome returns the home directory with symbolic links resolved,
// like the paths of the inventory, or "" if there is none; / counts as none,
// as in the detail panel.
func canonicalHome() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return ""
	}
	if c, ok := canonicalHomes.Load(home); ok {
		return c.(string)
	}
	c, err := filepath.EvalSymlinks(home)
	if err != nil {
		// A home directory that cannot be resolved still matches paths
		// written below it.
		c = filepath.Clean(home)
	}
	canonicalHomes.Store(home, c)
	return c
}

// matchBranch reports whether the checked-out branch contains the lowercase
// part. A detached or unknown HEAD has no branch; an unborn HEAD has the
// branch it will create.
func matchBranch(h domain.Known[domain.HeadState], part string) bool {
	return h.Valid && strings.Contains(strings.ToLower(h.Value.Branch), part)
}

type SortKey int

const (
	SortName SortKey = iota
	SortFamily
	SortCommitTime
	SortWorktree
	SortUpstream
	SortHealth
)

var SortKeys = []SortKey{SortName, SortFamily, SortCommitTime, SortWorktree, SortUpstream, SortHealth}

// SortKeyNamed returns the sort order with the name used in [ui].sort;
// config.SortOrders lists the names in the order of SortKeys.
func SortKeyNamed(name string) (SortKey, bool) {
	for i, n := range config.SortOrders {
		if n == name {
			return SortKey(i), true
		}
	}
	return SortName, false
}

func (k SortKey) String() string {
	switch k {
	case SortFamily:
		return "family"
	case SortCommitTime:
		return "latest commit"
	case SortWorktree:
		return "worktree state"
	case SortUpstream:
		return "upstream state"
	case SortHealth:
		return "health"
	}
	return "name"
}

// Sort orders repositories in place. health classifies a repository for
// SortHealth; nil classifies it without operation results. Name and path
// break ties so that the order is stable.
func Sort(repos []*domain.Repository, key SortKey, health func(*domain.Repository) Health) {
	var ranks map[*domain.Repository]int
	if key == SortHealth {
		if health == nil {
			now := time.Now()
			health = func(r *domain.Repository) Health { return healthOf(r, nil, now) }
		}
		ranks = make(map[*domain.Repository]int, len(repos))
		for _, r := range repos {
			ranks[r] = healthRank(health(r))
		}
	}
	sort.SliceStable(repos, func(i, j int) bool {
		a, b := repos[i], repos[j]
		switch key {
		case SortHealth:
			if ranks[a] != ranks[b] {
				return ranks[a] < ranks[b]
			}
		case SortFamily:
			if a.Family != b.Family {
				return a.Family < b.Family
			}
		case SortCommitTime:
			ta, tb := commitUnix(a), commitUnix(b)
			if ta != tb {
				return ta > tb
			}
		case SortWorktree:
			ra, rb := worktreeRank(a), worktreeRank(b)
			if ra != rb {
				return ra < rb
			}
		case SortUpstream:
			ra, rb := upstreamRank(a), upstreamRank(b)
			if ra != rb {
				return ra < rb
			}
		}
		na, nb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if na != nb {
			return na < nb
		}
		return a.Path < b.Path
	})
}

func commitUnix(r *domain.Repository) int64 {
	if r.LastCommit.Valid && r.LastCommit.Value != nil {
		return r.LastCommit.Value.Time.Unix()
	}
	return 0
}

// worktreeRank orders problems first: errors, conflicts, operations in
// progress, local changes, untracked files, clean.
func worktreeRank(r *domain.Repository) int {
	switch {
	case !r.IsAvailable() || !r.Worktree.Valid:
		return 0
	case r.Worktree.Value.Conflicts > 0:
		return 1
	case r.Operation.Valid && r.Operation.Value != domain.NoOperation:
		return 2
	case r.Worktree.Value.HasTrackedChanges():
		return 3
	case r.Worktree.Value.Untracked > 0:
		return 4
	}
	return 5
}

// upstreamRank orders diverged, behind, ahead, missing upstream, up to date.
// A branch without commits is not up to date, since Git compares it with
// nothing; it ranks with a missing upstream.
func upstreamRank(r *domain.Repository) int {
	if !r.IsAvailable() || !r.Upstream.Valid {
		return 0
	}
	u := r.Upstream.Value
	switch {
	case u.Diverged():
		return 1
	case u.Behind > 0:
		return 2
	case u.Ahead > 0:
		return 3
	case !u.Configured || u.Gone || r.Head.Valid && r.Head.Value.Unborn:
		return 4
	}
	return 5
}

// checkFamilies reports the first "family:" token of text that no
// repository of repos belongs to. Such a token, a typing error or the first
// word of a family name with a space, would select nothing, which a status
// check must not mistake for success.
// It takes the tokens from Compile and compares like Matches, so that it
// accepts exactly the tokens that can select a repository.
func checkFamilies(text string, repos []domain.Repository) error {
	for _, t := range (Filter{Text: text}).Compile().tokens {
		if t.kind != familyToken || t.text == "" {
			continue
		}
		if slices.ContainsFunc(repos, func(r domain.Repository) bool { return inFamily(&r, t.text) }) {
			continue
		}
		err := fmt.Errorf("%s%s: no repository in family %q", familyPrefix, t.text, t.text)
		if len(repos) == 0 {
			return err
		}
		var families []string
		for _, r := range repos {
			families = append(families, fmt.Sprintf("%q", r.Family))
		}
		slices.Sort(families)
		return fmt.Errorf("%w; use one of %s", err, strings.Join(slices.Compact(families), ", "))
	}
	return nil
}

// inFamily reports whether r belongs to the family named by the lowercase
// value of a "family:" token.
func inFamily(r *domain.Repository, name string) bool {
	return strings.EqualFold(string(r.Family), name)
}

// ValidateFilter reports the first token of text that cannot match: an
// unknown "is:" token, "family:" without a name, "branch:" or "path:"
// without text, or "is:marked" in a frontend without marks.
func ValidateFilter(text string, marks bool) error {
	for _, tok := range strings.Fields(strings.ToLower(text)) {
		switch {
		case tok == statePrefix+stateMarked && !marks:
			return fmt.Errorf("%s: repositories cannot be marked here", tok)
		case strings.HasPrefix(tok, statePrefix) && !slices.Contains(StateKeywords, tok):
			return fmt.Errorf("unknown state %q; use one of %s", tok, strings.Join(StateKeywords, ", "))
		case tok == familyPrefix:
			return fmt.Errorf("%s needs a family name", tok)
		case tok == branchPrefix:
			return fmt.Errorf("%s needs part of a branch name", tok)
		case tok == pathPrefix:
			return fmt.Errorf("%s needs part of a path", tok)
		}
	}
	return nil
}
