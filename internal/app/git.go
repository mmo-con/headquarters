package app

import (
	"context"

	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/git"
)

// gitClient is what the application services need from Git, which
// *git.Client implements. It is declared here, where it is used, so that a
// test can stand in for Git, and it lists no method that no service calls.
type gitClient interface {
	Inspect(ctx context.Context, loc domain.Location, opts git.InspectOptions) (domain.Inspection, error)
	Fetch(ctx context.Context, loc domain.Location, opts git.FetchOptions) error
	MergeFastForwardOnly(ctx context.Context, loc domain.Location, target string) error
	RecentCommits(ctx context.Context, loc domain.Location, head string, n int) ([]domain.CommitSummary, error)
	IncomingCommits(ctx context.Context, loc domain.Location, head, upstream string, n int) ([]domain.CommitSummary, error)
	OutgoingCommits(ctx context.Context, loc domain.Location, head, upstream string, n int) ([]domain.CommitSummary, error)
	UnpublishedCommits(ctx context.Context, loc domain.Location, head string, n int) ([]domain.CommitSummary, int, error)
	CommitDetails(ctx context.Context, loc domain.Location, commit string) (domain.CommitDetails, error)
	FileDiff(ctx context.Context, loc domain.Location, ch domain.Change, unborn bool) (domain.Diff, error)
	CommitDiff(ctx context.Context, loc domain.Location, commit string) (domain.Diff, error)
	ReadBranchCleanup(ctx context.Context, loc domain.Location, remote string, recheck *git.Recheck) (git.BranchCleanup, error)
	DeleteBranch(ctx context.Context, loc domain.Location, name string) error
	DeleteBranchRef(ctx context.Context, loc domain.Location, name, commit string) error
	ReadBranchTip(ctx context.Context, loc domain.Location, name, upstream string) (git.BranchTip, error)
	FastForwardBranch(ctx context.Context, loc domain.Location, name, from, to string) error
	SwitchBranch(ctx context.Context, loc domain.Location, name string) error
}

var _ gitClient = (*git.Client)(nil)
