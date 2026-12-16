package git

import (
	"os"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

func exists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Lstat(path)
	return err == nil
}

// operationInProgress inspects marker files without starting a process.
func operationInProgress(m domain.Markers) domain.OperationInProgress {
	switch {
	case exists(m.RebaseMerge) || exists(m.RebaseApply):
		return domain.Rebasing
	case exists(m.MergeHead):
		return domain.Merging
	case exists(m.CherryPickHead):
		return domain.CherryPicking
	case exists(m.RevertHead):
		return domain.Reverting
	case exists(m.BisectLog):
		return domain.Bisecting
	}
	return domain.NoOperation
}

// fetchHeadTime returns the modification time of FETCH_HEAD, or nil if the
// worktree has never been fetched, and whether the file is empty. If
// FETCH_HEAD cannot be checked, the time is unknown and the error says why,
// so that it is not mistaken for a repository that was never fetched
// (ADR 0080).
func fetchHeadTime(path string) (at domain.Known[*time.Time], empty bool, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return domain.KnownValue[*time.Time](nil), false, nil
		}
		return domain.Known[*time.Time]{}, false, err
	}
	t := fi.ModTime()
	return domain.KnownValue(&t), fi.Size() == 0, nil
}
