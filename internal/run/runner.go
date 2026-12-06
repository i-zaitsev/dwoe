// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"fmt"
	"time"

	"github.com/i-zaitsev/dwoe/internal/run/rundir"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// Runner creates, starts, stops and destroys runs in a sandbox runtime. It
// embeds [Viewer] for reading them.
type Runner struct {
	*Viewer
	store Store
	rt    sandbox.Runtime
}

// NewRunner returns a runner that keeps run directories under dataDir and
// records in store, and executes runs in rt.
func NewRunner(dataDir string, store Store, rt sandbox.Runtime) *Runner {
	return &Runner{Viewer: NewViewer(dataDir, store), store: store, rt: rt}
}

// load returns the stored record of the run id with its task, without
// observing the run directory.
func (r *Runner) load(id string) (*Run, error) {
	rec, err := r.store.Load(id)
	if err != nil {
		return nil, fmt.Errorf("load state: %w", err)
	}
	cfg, err := rec.Dir().LoadTask()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	return &Run{Record: rec, Task: cfg}, nil
}

// finish records the exit code of the execution that seen describes and, for a
// zero code, marks the run directory as done. It reports whether the record
// changed, which it does not if the run was closed or started again since seen
// was loaded.
func (r *Runner) finish(seen *Record, code int, at time.Time) (bool, error) {
	var (
		changed bool
		done    rundir.Dir
	)
	err := r.store.Update(seen.ID, func(rec *Record) error {
		if !sameStart(rec, seen) {
			return nil
		}
		changed = rec.Finish(code, at)
		if changed && code == 0 {
			done = rec.Dir()
		}
		return nil
	})
	if err != nil || done == "" {
		return changed, err
	}
	cfg, err := done.LoadTask()
	if err != nil {
		return changed, err
	}
	return changed, done.MarkDone(cfg)
}

// sameStart reports whether a and b record the same execution of a run.
func sameStart(a, b *Record) bool {
	if a.StartedAt == nil || b.StartedAt == nil {
		return a.StartedAt == b.StartedAt
	}
	return a.StartedAt.Equal(*b.StartedAt)
}
