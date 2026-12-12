// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"slices"
	"strings"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/workspace"
)

// Viewer reads runs, their logs, diffs and batches. It does not change the
// stored state.
type Viewer struct {
	dataDir string
	store   Reader
}

// NewViewer returns a read-only view of the runs in store, whose run
// directories are under dataDir.
func NewViewer(dataDir string, store Reader) *Viewer {
	return &Viewer{dataDir: dataDir, store: store}
}

// Get returns the run id with its task, as observed from the run directory.
func (v *Viewer) Get(id string) (*Run, error) {
	rec, err := v.store.Load(id)
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	cfg, err := rec.Dir().LoadTask()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	return &Run{Record: observed(rec), Task: cfg}, nil
}

// GetByName returns the run with the given name, or a [NotFoundError]. Of
// several runs with that name, a running one wins, and then the newest.
func (v *Viewer) GetByName(name string) (*Run, error) {
	records, err := v.store.List()
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	var best *Record
	for _, rec := range records {
		if rec.Name == name && (best == nil || preferred(rec, best)) {
			best = rec
		}
	}
	if best == nil {
		return nil, &NotFoundError{ID: name}
	}
	return v.Get(best.ID)
}

// preferred reports whether a is a better match for a name than b: a running
// run before a closed one, then the newer one, then the smaller ID.
func preferred(a, b *Record) bool {
	if aRuns, bRuns := a.Status == StatusRunning, b.Status == StatusRunning; aRuns != bRuns {
		return aRuns
	}
	switch {
	case a.CreatedAt != nil && b.CreatedAt != nil && !a.CreatedAt.Equal(*b.CreatedAt):
		return a.CreatedAt.After(*b.CreatedAt)
	case (a.CreatedAt == nil) != (b.CreatedAt == nil):
		return a.CreatedAt != nil
	}
	return a.ID < b.ID
}

// Resolve returns the run whose ID, name or unique ID prefix is nameOrID.
func (v *Viewer) Resolve(nameOrID string) (*Run, error) {
	if r, err := v.Get(nameOrID); err == nil {
		return r, nil
	}
	if r, err := v.GetByName(nameOrID); err == nil {
		return r, nil
	}
	return v.ResolvePrefix(nameOrID)
}

// ResolvePrefix returns the run whose ID starts with prefix. It fails with an
// [AmbiguousMatchError] when several do. An empty prefix matches no run.
func (v *Viewer) ResolvePrefix(prefix string) (*Run, error) {
	if prefix == "" {
		return nil, &NotFoundError{ID: prefix}
	}
	records, err := v.store.List()
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	var ids []string
	for _, rec := range records {
		if strings.HasPrefix(rec.ID, prefix) {
			ids = append(ids, rec.ID)
		}
	}
	switch len(ids) {
	case 0:
		return nil, &NotFoundError{ID: prefix}
	case 1:
		return v.Get(ids[0])
	default:
		slices.Sort(ids)
		return nil, &AmbiguousMatchError{Prefix: prefix, IDs: ids}
	}
}

// List returns all runs, newest first, then by name and ID. A run whose task
// cannot be read is listed without it.
func (v *Viewer) List() ([]*Run, error) {
	records, err := v.store.List()
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	out := make([]*Run, 0, len(records))
	for _, rec := range records {
		cfg, errLoad := rec.Dir().LoadTask()
		if errLoad != nil {
			slog.Warn("run: load config", "id", rec.ID, "err", errLoad)
		}
		out = append(out, &Run{Record: observed(rec), Task: cfg})
	}
	slices.SortFunc(out, func(x, y *Run) int {
		a, b := x.CreatedAt, y.CreatedAt
		switch {
		case a == nil && b == nil:
		case a == nil:
			return 1
		case b == nil:
			return -1
		case !a.Equal(*b):
			return b.Compare(*a)
		}
		if byName := strings.Compare(x.Name, y.Name); byName != 0 {
			return byName
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out, nil
}

// Diff returns the changes committed in the workspace of the run id since its
// base revision.
func (v *Viewer) Diff(id string) (*workspace.DiffInfo, error) {
	rec, err := v.store.Load(id)
	if err != nil {
		return nil, fmt.Errorf("diff: %w", err)
	}
	info, err := workspace.Changes(rec.Dir().Work(), rec.BaseRev)
	if err != nil {
		return nil, fmt.Errorf("diff: %w", err)
	}
	return info, nil
}

// Logs returns the log of the run id. With tail set, the reader keeps
// returning new output until the run is closed or ctx is done.
func (v *Viewer) Logs(ctx context.Context, id string, tail bool) (io.ReadCloser, error) {
	rec, err := v.store.Load(id)
	if err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	if !tail {
		f, errOpen := rec.Dir().OpenLog()
		if errOpen != nil {
			return nil, fmt.Errorf("logs: %w", errOpen)
		}
		return f, nil
	}
	return rec.Dir().FollowLog(ctx, func() bool { return v.closed(id) }), nil
}

// BatchRecords returns the batch records of the data directory, or none if no
// batch has been saved yet.
func (v *Viewer) BatchRecords() ([]*batch.Record, error) {
	records, err := batch.ReadRecords(v.dataDir, "")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return records, err
}

// closed reports whether the run id is observed as no longer running.
func (v *Viewer) closed(id string) bool {
	rec, err := v.store.Load(id)
	if err != nil {
		return true
	}
	return observed(rec).Status != StatusRunning
}

// observed returns a copy of rec as [Observe] shows it for the exit in its run
// directory.
func observed(rec *Record) *Record {
	seen := Observe(*rec, rec.Dir().Exit())
	return &seen
}
