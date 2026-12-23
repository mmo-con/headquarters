package git

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// Inspect reads the state of one worktree with three Git processes; a
// detached HEAD needs a fourth one for the latest commit, as does a branch
// that another program moves during the inspection, and Git older than 2.35
// another one for the stash count.
// Fields that could not be determined stay invalid; the returned error
// describes the first failure. The configuration is read before git status,
// which runs no clean filter that the repository configuration defines
// (ADR 0082); if it cannot be read, nothing else is.
func (c *Client) Inspect(ctx context.Context, loc domain.Location, opts InspectOptions) (domain.Inspection, error) {
	var in domain.Inspection
	root := loc.WorktreeRoot

	operation, operationErr := operationInProgress(loc.Markers)
	in.Operation = operation
	fetchHead, fetchEmpty, fetchErr := fetchHeadTime(loc.Markers.FetchHead)
	in.FetchHead, in.FetchHeadEmpty = fetchHead, fetchEmpty

	cfg, err := c.readInspectConfig(ctx, root)
	if err != nil {
		return in, fmt.Errorf("inspection failed: %w", err)
	}
	in.Remotes = domain.KnownValue(cfg.remotes)

	untracked := opts.Untracked
	if untracked == "" {
		untracked = domain.UntrackedNormal
	}
	st, err := c.status(ctx, root, cfg, untracked, 0)
	if err != nil {
		return in, fmt.Errorf("inspection failed: %w", err)
	}
	in.Head = domain.KnownValue(st.Head)
	in.Worktree = domain.KnownValue(st.Worktree)
	in.Changes = domain.KnownValue(st.changeList())
	in.Upstream = domain.KnownValue(st.Upstream)

	var firstErr error
	if operationErr != nil {
		firstErr = fmt.Errorf("checking for an operation in progress failed: %w", operationErr)
	}
	if fetchErr != nil && firstErr == nil {
		firstErr = fmt.Errorf("reading the fetch time failed: %w", fetchErr)
	}
	if c.stashHeader {
		in.Stashes = domain.KnownValue(st.Stashes)
	} else {
		// --ignore-missing prints 0 if refs/stash does not exist.
		res, err := c.run.read(ctx, root, "rev-list", "--walk-reflogs", "--count", "--ignore-missing", "refs/stash")
		if err == nil {
			var n int
			n, err = strconv.Atoi(strings.TrimSpace(string(res.stdout)))
			if err == nil {
				in.Stashes = domain.KnownValue(n)
			}
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("reading stash entries failed: %w", err)
		}
	}

	var commit *domain.CommitSummary
	if opts.Branches || (!st.Head.Unborn && !st.Head.Detached) {
		args := []string{"for-each-ref", "--format=" + branchRefFields.format(), "refs/heads"}
		if !opts.Branches {
			args[2] += "/" + st.Head.Branch
		}
		args = append(args, upstreamPatterns(st.Upstream, opts.Branches)...)
		res, err := c.run.read(ctx, root, args...)
		if err == nil {
			var refs branchRefs
			refs, err = parseBranches(res.stdout)
			if err == nil {
				// The branch may have moved or changed since git status ran;
				// the commit must be that of the head it reported.
				if refs.current != nil && refs.current.ID == st.Head.CommitID {
					commit = refs.current
				}
				if opts.Branches {
					in.Branches = domain.KnownValue(refs.branches)
				}
				if refs.currentName == st.Head.Branch && refs.currentUpstream == st.Upstream.Ref {
					in.Upstream.Value.CommitID = refs.upstreamID
				}
			}
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("reading branches failed: %w", err)
		}
	}
	switch {
	case st.Head.Unborn:
		in.LastCommit = domain.KnownValue[*domain.CommitSummary](nil)
	case commit != nil:
		in.LastCommit = domain.KnownValue(commit)
	default:
		// Detached HEAD, or the branch changed after status ran: the commit
		// is read by the ID that git status reported, not by HEAD.
		res, err := c.run.read(ctx, root, "log", "-1", "--no-color", "--no-show-signature", "--format="+commitFormat,
			st.Head.CommitID, "--")
		if err == nil {
			commit, err = parseCommit(res.stdout)
			if err == nil {
				in.LastCommit = domain.KnownValue(commit)
			}
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("reading latest commit failed: %w", err)
		}
	}

	return in, firstErr
}

// readInspectConfig reads the remotes and the clean filters of the
// repository configuration. It lists the whole configuration instead of
// selecting keys with --get-regexp: how a regular expression treats bytes
// that are invalid in the locale depends on the C library, and a filter that
// is not found would run (ADR 0082).
func (c *Client) readInspectConfig(ctx context.Context, root string) (repositoryConfig, error) {
	res, err := c.run.read(ctx, root, "config", "-z", "--show-scope", "--list")
	if err != nil {
		return repositoryConfig{}, fmt.Errorf("reading the configuration failed: %w", err)
	}
	return parseInspectConfig(res.stdout)
}

// commitFormat is the git log format of a commit line: its ID, short ID,
// author, commit time, parents, and subject, NUL-separated. The subject
// comes last, since it is the only field that may contain spaces and the
// parents are separated by them.
const commitFormat = "%H%x00%h%x00%an%x00%ct%x00%P%x00%s"

func parseCommit(out []byte) (*domain.CommitSummary, error) {
	parts := strings.SplitN(strings.TrimSuffix(string(out), "\n"), "\x00", 6)
	if len(parts) != 6 {
		return nil, errors.New("unexpected git log output")
	}
	ts, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("unexpected commit timestamp %q", parts[3])
	}
	return &domain.CommitSummary{
		ID: parts[0], ShortID: parts[1], Author: parts[2],
		Time: time.Unix(ts, 0), Parents: len(strings.Fields(parts[4])), Subject: parts[5],
	}, nil
}

// branchRef is one ref as the inspection reads it: the full refname, the
// upstream in short and full form, and the latest commit with its parents,
// so that a merge is known without another process.
type branchRef struct {
	// head is "*" for the branch checked out in the worktree that was read.
	head, name, upstream, upstreamRef, track, worktree   string
	commit, shortID, author, committed, subject, aliasOf string
	// parents are the IDs of the parents of the commit, separated by spaces.
	parents string
}

var branchRefFields = refReader[branchRef]{
	{"HEAD", func(r *branchRef, v string) { r.head = v }},
	{"refname", func(r *branchRef, v string) { r.name = v }},
	{"upstream:short", func(r *branchRef, v string) { r.upstream = v }},
	{"upstream", func(r *branchRef, v string) { r.upstreamRef = v }},
	{"upstream:track,nobracket", func(r *branchRef, v string) { r.track = v }},
	{"worktreepath", func(r *branchRef, v string) { r.worktree = v }},
	{"objectname", func(r *branchRef, v string) { r.commit = v }},
	{"objectname:short", func(r *branchRef, v string) { r.shortID = v }},
	{"authorname", func(r *branchRef, v string) { r.author = v }},
	{"committerdate:unix", func(r *branchRef, v string) { r.committed = v }},
	{"subject", func(r *branchRef, v string) { r.subject = v }},
	{"symref", func(r *branchRef, v string) { r.aliasOf = v }},
	{"parent", func(r *branchRef, v string) { r.parents = v }},
}

// upstreamPatterns returns for-each-ref patterns that select the upstream ref
// named by status in short form, so that the same process reports its commit.
// A short name is relative to refs/, refs/heads/, or refs/remotes/; refnames
// contain no glob characters, so the patterns match literally.
func upstreamPatterns(u domain.UpstreamState, allBranches bool) []string {
	if !u.Configured || u.Gone || u.Ref == "" {
		return nil
	}
	patterns := []string{"refs/remotes/" + u.Ref, "refs/" + u.Ref}
	if !allBranches {
		patterns = append(patterns, "refs/heads/"+u.Ref)
	}
	return patterns
}

// branchRefs is the parsed output of for-each-ref in the format of
// branchRefFields.
type branchRefs struct {
	branches []domain.BranchState
	// current is the latest commit of the branch checked out in this
	// worktree, and currentName and currentUpstream name that branch and its
	// upstream in short form.
	current         *domain.CommitSummary
	currentName     string
	currentUpstream string
	// upstreamID is the commit of the current branch's upstream if the output
	// contains that ref.
	upstreamID string
}

// parseBranches parses for-each-ref output in the format of
// branchRefFields. Refs outside refs/heads/ only supply the commit of an
// upstream.
func parseBranches(out []byte) (branchRefs, error) {
	refs, err := branchRefFields.parse(out)
	if err != nil {
		return branchRefs{}, err
	}
	var res branchRefs
	var upstream string
	commits := map[string]string{}
	for _, ref := range refs {
		commits[ref.name] = ref.commit
		name, local := strings.CutPrefix(ref.name, "refs/heads/")
		if !local {
			continue
		}
		ts, err := strconv.ParseInt(ref.committed, 10, 64)
		if err != nil {
			return branchRefs{}, fmt.Errorf("unexpected commit timestamp %q", ref.committed)
		}
		b := domain.BranchState{
			Name: name, CommitID: ref.commit, Upstream: ref.upstream, UpstreamRef: ref.upstreamRef,
			CommitTime: time.Unix(ts, 0), ShortID: ref.shortID, Author: ref.author, Subject: ref.subject,
			AliasOf: ref.aliasOf, Parents: len(strings.Fields(ref.parents)),
			Current: ref.head == "*", Worktree: ref.worktree,
		}
		if b.Current {
			b.Worktree = ""
			res.current = &domain.CommitSummary{ID: ref.commit, ShortID: ref.shortID, Author: ref.author, Time: b.CommitTime,
				Subject: ref.subject, Parents: b.Parents}
			res.currentName, res.currentUpstream, upstream = name, ref.upstream, ref.upstreamRef
		}
		if b.Upstream != "" {
			if err := parseTrack(ref.track, &b); err != nil {
				return branchRefs{}, err
			}
		}
		res.branches = append(res.branches, b)
	}
	if upstream != "" {
		res.upstreamID = commits[upstream]
	}
	return res, nil
}

// parseTrack parses %(upstream:track,nobracket): empty, "gone", or
// "ahead N", "behind N", "ahead N, behind M".
func parseTrack(s string, b *domain.BranchState) error {
	if s == "" {
		return nil
	}
	if s == "gone" {
		b.Gone = true
		return nil
	}
	for _, part := range strings.Split(s, ", ") {
		word, num, _ := strings.Cut(part, " ")
		n, err := strconv.Atoi(num)
		if err != nil {
			return fmt.Errorf("unexpected tracking state %q", s)
		}
		switch word {
		case "ahead":
			b.Ahead = n
		case "behind":
			b.Behind = n
		default:
			return fmt.Errorf("unexpected tracking state %q", s)
		}
	}
	return nil
}
