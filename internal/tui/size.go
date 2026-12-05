package tui

import (
	"fmt"

	"github.com/mmo-con/headquarters/internal/app"
	"github.com/mmo-con/headquarters/internal/domain"
	"github.com/mmo-con/headquarters/internal/jobs"
)

// sizeEntry is the store size of a repository as of an inspection.
type sizeEntry struct {
	generation uint64
	size       int64
	err        error
}

// sizeRequest is the pending read of the store size of the selection.
type sizeRequest struct {
	batch      uint64
	repo       domain.RepositoryID
	generation uint64
}

// requestSize reads the store size of the selected repository in the
// background unless it is cached for its last inspection, so a refresh,
// fetch, or update reads it again. Like the commit lists, it is read only
// while the detail panel is shown, and a request for another repository is
// cancelled.
func (m *Model) requestSize() {
	r := m.current()
	if !m.details || r == nil || m.currentRow().count > 0 || !r.IsAvailable() || !loaded(r) {
		return
	}
	gen := r.Inspected.Generation
	if e, ok := m.sizes[r.ID]; ok && e.generation == gen {
		return
	}
	if p := m.sizePending; p != nil {
		if p.repo == r.ID && p.generation == gen {
			return
		}
		m.forget(p.batch)
	}
	job := app.SizeJob(m.app.Git, *r, m.app.Config.Git.InspectionTimeout)
	m.sizePending = &sizeRequest{batch: m.submit([]jobs.Job{job}, m.applySize), repo: r.ID, generation: gen}
}

// applySize stores the result of the pending size request.
func (m *Model) applySize(ev jobs.Event, _ map[domain.RepositoryID]bool) {
	p := m.sizePending
	if p == nil || !ev.Result.Status.Final() {
		return
	}
	m.sizePending = nil
	delete(m.routes, ev.BatchID)
	payload, ok := ev.Payload.(app.SizePayload)
	if !ok || payload.Generation != p.generation {
		return
	}
	m.sizes[p.repo] = sizeEntry{generation: p.generation, size: payload.Size, err: ev.Result.Error}
}

// dropSizes forgets the pending request and the cached sizes.
func (m *Model) dropSizes() {
	if p := m.sizePending; p != nil {
		m.forget(p.batch)
		m.sizePending = nil
	}
	m.sizes = map[domain.RepositoryID]sizeEntry{}
}

// storeSize returns the text of the store size of r for its last
// inspection: the size, unknown if it could not be read, or "" while it is
// read.
func (m *Model) storeSize(r *domain.Repository) string {
	e, ok := m.sizes[r.ID]
	switch {
	case !ok || e.generation != r.Inspected.Generation:
		return ""
	case e.err != nil:
		return "unknown"
	}
	return storeSizeText(e.size)
}

// storeSizeText formats a size in binary units, with one decimal below 100.
func storeSizeText(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	v := float64(bytes) / 1024
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if v < 100 {
		return fmt.Sprintf("%.1f %s", v, units[i])
	}
	return fmt.Sprintf("%.0f %s", v, units[i])
}
