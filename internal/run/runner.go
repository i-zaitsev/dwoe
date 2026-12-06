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

// finish records the exit code of the run id and, for a zero code, marks the
// run directory as done. It does nothing if the run is no longer running.
func (r *Runner) finish(id string, code int, at time.Time) error {
	var done rundir.Dir
	err := r.store.Update(id, func(rec *Record) error {
		if rec.Finish(code, at) && code == 0 {
			done = rec.Dir()
		}
		return nil
	})
	if err != nil || done == "" {
		return err
	}
	cfg, err := done.LoadTask()
	if err != nil {
		return err
	}
	return done.MarkDone(cfg)
}
