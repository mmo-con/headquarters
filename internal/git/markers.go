package git

import (
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/mmo-con/headquarters/internal/domain"
)

// exists reports whether path exists. An error other than a missing file is
// returned, so that a marker that cannot be checked is not taken for none.
func exists(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// operationInProgress inspects marker files without starting a process. If
// a marker cannot be checked, the operation is unknown and the error says
// why (ADR 0006).
func operationInProgress(m domain.Markers) (domain.Known[domain.OperationInProgress], error) {
	for _, c := range []struct {
		paths []string
		op    domain.OperationInProgress
	}{
		{[]string{m.RebaseMerge, m.RebaseApply}, domain.Rebasing},
		{[]string{m.MergeHead}, domain.Merging},
		{[]string{m.CherryPickHead}, domain.CherryPicking},
		{[]string{m.RevertHead}, domain.Reverting},
		{[]string{m.BisectLog}, domain.Bisecting},
	} {
		for _, p := range c.paths {
			ok, err := exists(p)
			if err != nil {
				return domain.Known[domain.OperationInProgress]{}, err
			}
			if ok {
				return domain.KnownValue(c.op), nil
			}
		}
	}
	return domain.KnownValue(domain.NoOperation), nil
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
