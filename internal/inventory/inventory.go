// Package inventory combines explicit repositories and bounded discovery into
// the set of dashboard entries.
package inventory

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/mmo-con/headquarters/internal/config"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
)

// Validator classifies candidate paths.
type Validator interface {
	Validate(ctx context.Context, path string) git.Validation
}

// Result is the resolved inventory.
type Result struct {
	Repositories []domain.Repository
	Warnings     []string
}

type candidate struct {
	id        identity
	explicit  *config.Repository
	discovery *config.Discovery
}

// discoverFunc walks one discovery root; Discover outside of tests.
type discoverFunc func(context.Context, config.Discovery) (paths, warnings []string)

// discoveryLimit is the time all discovery roots together have: ten
// inspection timeouts, far beyond the walk of a responsive root.
func discoveryLimit(timeout time.Duration) time.Duration { return timeout * 10 }

// discoveryRootResult is what the walk of one discovery root found.
type discoveryRootResult struct {
	root     *config.Discovery
	paths    []string
	warnings []string
}

// discoverRootResults walks the roots concurrently with one deadline, so
// that a root on an unreachable mount cannot keep the inventory loading
// (ADR 0002). A walk that stops at the deadline keeps what it found; a
// root whose walk does not return, such as one blocked in a stat, is left
// out. Either is reported as a warning. A cancellation of parent ends the
// wait at once and adds no such warning, since the caller reports it. The
// results are in the order of roots.
func discoverRootResults(parent context.Context, roots []config.Discovery, timeout time.Duration, discover discoverFunc) []discoveryRootResult {
	limit := discoveryLimit(timeout)
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	type walked struct {
		paths, warnings []string
		stopped         bool
	}
	results := make([]chan walked, len(roots))
	for i := range roots {
		results[i] = make(chan walked, 1)
		go func(i int) {
			p, w := discover(ctx, roots[i])
			results[i] <- walked{paths: p, warnings: w, stopped: ctx.Err() != nil}
		}(i)
	}
	// A walk notices the deadline only between directories, so the roots
	// get a grace period to return what they found.
	wait := time.NewTimer(limit + limit/20)
	defer wait.Stop()
	expired := false
	out := make([]discoveryRootResult, len(roots))
	for i, result := range results {
		out[i].root = &roots[i]
		var got walked
		var ok bool
		if expired {
			select {
			case got = <-result:
				ok = true
			default:
			}
		} else {
			select {
			case got = <-result:
				ok = true
			case <-wait.C:
				expired = true
			case <-parent.Done():
				expired = true
			}
		}
		switch {
		case parent.Err() != nil:
			out[i].paths, out[i].warnings = got.paths, got.warnings
		case !ok:
			out[i].warnings = []string{fmt.Sprintf("discovery root %s did not respond within %v; its repositories are left out", roots[i].Root, limit)}
		case got.stopped:
			out[i].paths = got.paths
			out[i].warnings = append(got.warnings, fmt.Sprintf("discovery of %s stopped after %v; its repositories may be incomplete", roots[i].Root, limit))
		default:
			out[i].paths, out[i].warnings = got.paths, got.warnings
		}
	}
	return out
}

// Build resolves the inventory according to the precedence rules: explicit
// entries always win, enabled = false suppresses a repository, and the first
// discovery root in configuration order supplies discovery defaults.
func Build(ctx context.Context, cfg *config.Config, v Validator) Result {
	// config.Parse rejects a timeout or parallelism below 1; a configuration
	// built without it gets the default timeout and one validation at a
	// time, instead of validations that time out at once or never start.
	timeout := cfg.Git.InspectionTimeout
	if timeout <= 0 {
		timeout = config.DefaultInspectionTimeout
	}
	parallel := max(cfg.Git.InspectionParallelism, 1)
	var res Result
	var cands []*candidate
	find := func(id identity) *candidate {
		for _, c := range cands {
			if c.id.same(id) {
				return c
			}
		}
		return nil
	}

	for i := range cfg.Repositories {
		r := &cfg.Repositories[i]
		id := newIdentity(r.Path)
		if c := find(id); c != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("repository %s is configured more than once; using the first entry", r.Path))
			continue
		}
		cands = append(cands, &candidate{id: id, explicit: r})
	}

	for _, discovered := range discoverRootResults(ctx, cfg.Discovery, timeout, Discover) {
		d := discovered.root
		paths, warns := discovered.paths, discovered.warnings
		res.Warnings = append(res.Warnings, warns...)
		for _, p := range paths {
			id := newIdentity(p)
			c := find(id)
			if c == nil {
				cands = append(cands, &candidate{id: id, discovery: d})
				continue
			}
			if c.discovery == nil {
				c.discovery = d
			} else if c.discovery != d {
				res.Warnings = append(res.Warnings, fmt.Sprintf("repository %s is found by discovery roots %s and %s; using %s",
					id.path, c.discovery.Root, d.Root, c.discovery.Root))
			}
		}
	}

	var included []*candidate
	for _, c := range cands {
		if c.explicit != nil && !c.explicit.Enabled {
			continue
		}
		included = append(included, c)
	}

	repos := make([]*domain.Repository, len(included))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, c := range included {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, c *candidate) {
			defer wg.Done()
			defer func() { <-sem }()
			vctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			repos[i] = resolve(vctx, cfg, c, v)
		}(i, c)
	}
	wg.Wait()

	for _, r := range repos {
		if r != nil {
			res.Repositories = append(res.Repositories, *r)
		}
	}
	disambiguate(res.Repositories, explicitNames(included))
	return res
}

func resolve(ctx context.Context, cfg *config.Config, c *candidate, v Validator) *domain.Repository {
	r := &domain.Repository{
		ID:        domain.RepositoryID(c.id.path),
		Path:      c.id.path,
		Name:      filepath.Base(c.id.path),
		Family:    domain.UngroupedFamily,
		Untracked: domain.UntrackedMode(cfg.Git.Untracked),
		Source:    domain.InventorySourceDiscovered,
		BranchPolicy: domain.BranchPolicy{
			Enabled: cfg.Branches.Enabled,
			Pinned:  cfg.Branches.Pinned,
			Ignore:  cfg.Branches.Ignore,
			MaxAge:  cfg.Branches.MaxAge,
		},
	}
	ws := ""
	if c.discovery != nil {
		if c.discovery.Family != "" {
			r.Family = domain.FamilyID(c.discovery.Family)
		}
		ws = c.discovery.Workspace
		r.DiscoveryRoot = c.discovery.Root
	}
	if e := c.explicit; e != nil {
		r.Source = domain.InventorySourceExplicit
		if e.Name != "" {
			r.Name = e.Name
		}
		if e.Family != "" {
			r.Family = domain.FamilyID(e.Family)
		}
		if e.Workspace != "" {
			ws = e.Workspace
		}
		if e.Untracked != "" {
			r.Untracked = domain.UntrackedMode(e.Untracked)
		}
		if e.PinnedBranches != nil {
			r.BranchPolicy.Pinned = e.PinnedBranches
			r.BranchPolicy.ReportMissing = true
		}
		if e.PrimaryRemote != "" || e.ExpectedURL != "" {
			r.ExpectedRemote = &domain.ExpectedRemote{Name: e.PrimaryRemote, URL: e.ExpectedURL}
		}
	}

	if ws != "" && !filepath.IsAbs(ws) {
		ws = filepath.Join(r.Path, ws)
	}
	r.Workspace = ws

	val := v.Validate(ctx, r.Path)
	r.Availability = val.Availability
	r.EntryError = val.Err
	r.Location = val.Location
	if val.Availability == domain.Available {
		r.StoreID = domain.StoreID(val.Location.CommonDir)
		return r
	}
	if c.explicit == nil && val.Availability != domain.UntrustedOwner && val.Availability != domain.ValidationFailed {
		return nil // discovered non-repositories are ignored
	}
	return r
}
