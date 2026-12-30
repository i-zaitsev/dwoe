// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package run runs a task once on a copy of a workspace in a sandbox. It holds
// the persisted [Record] of a run and its state transitions, the read-only
// [Viewer], and the [Runner] that creates, starts and closes runs.
package run

import (
	"fmt"
	"time"

	"github.com/i-zaitsev/dwoe/internal/run/rundir"
)

// Status values of a [Record]. A run goes from pending to running, and then to
// completed, failed or stopped.
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusStopped   = "stopped"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
)

// Record is the persisted state of a run: its status, its sandbox and its
// outcome. The task of the run is stored in its run directory, see [Run].
type Record struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Status     string     `json:"status"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	ErrorMsg   string     `json:"error_msg,omitempty"`
	BasePath   string     `json:"base_path"`
	CreatedAt  *time.Time `json:"created_at,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	ParentID   string     `json:"parent_id,omitempty"`
	Sandbox    string     `json:"sandbox,omitempty"`
	Runtime    string     `json:"runtime,omitempty"`
	BaseRev    string     `json:"base_rev,omitempty"`
}

// ExitStatus returns a short description of how the run ended: "success", the
// error message, "exit code N", or "pending" while there is no outcome.
func (r *Record) ExitStatus() string {
	if r.ExitCode == nil {
		if r.ErrorMsg != "" {
			return r.ErrorMsg
		}
		return "pending"
	}
	if *r.ExitCode == 0 {
		return "success"
	}
	if r.ErrorMsg != "" {
		return r.ErrorMsg
	}
	return fmt.Sprintf("exit code %d", *r.ExitCode)
}

// RuntimeName returns the name of the runtime that last started the run:
// the stored name, "docker" for a started run that has none, and an empty
// string for a run that never started.
func (r *Record) RuntimeName() string {
	switch {
	case r.Runtime != "":
		return r.Runtime
	case r.StartedAt != nil:
		return "docker"
	default:
		return ""
	}
}

// Dir returns the run directory of the record.
func (r *Record) Dir() rundir.Dir {
	return rundir.Dir(r.BasePath)
}

// Closed reports whether the run is stopped, completed or failed.
func (r *Record) Closed() bool {
	return r.Status == StatusStopped || r.Status == StatusCompleted || r.Status == StatusFailed
}

// Start marks the run as running in the sandbox box of the runtime rt since
// now, and clears the outcome of an earlier execution. It fails unless the run
// is pending or stopped.
func (r *Record) Start(box, rt string, now time.Time) error {
	if r.Status != StatusPending && r.Status != StatusStopped {
		return fmt.Errorf("invalid status %q", r.Status)
	}
	r.Status = StatusRunning
	r.Sandbox = box
	r.Runtime = rt
	r.StartedAt = &now
	r.FinishedAt = nil
	r.ExitCode = nil
	r.ErrorMsg = ""
	return nil
}

// Finish records the exit code of a running run at the time at: completed for
// zero, failed otherwise. It reports whether the record changed, which it does
// only for a running run.
func (r *Record) Finish(code int, at time.Time) bool {
	if r.Status != StatusRunning {
		return false
	}
	r.ExitCode = &code
	r.FinishedAt = &at
	if code == 0 {
		r.Status = StatusCompleted
		return true
	}
	r.Status = StatusFailed
	r.ErrorMsg = fmt.Sprintf("exit code %d", code)
	return true
}

// Stop marks a run as stopped by the user at the time at if the run was in the StatusRunning state.
// It reports whether the record changed.
func (r *Record) Stop(at time.Time) bool {
	if r.Status != StatusRunning {
		return false
	}
	r.Status = StatusStopped
	r.FinishedAt = &at
	r.ErrorMsg = "stopped by user"
	return true
}

// Lose marks a run as failed at the time at because its sandbox is gone.
// The status change only happens if the run is in the StatusRunning state.
// It reports whether the record changed.
func (r *Record) Lose(at time.Time) bool {
	if r.Status != StatusRunning {
		return false
	}
	r.Status = StatusFailed
	r.FinishedAt = &at
	r.ErrorMsg = "sandbox lost"
	return true
}

// Reopen turns a completed or failed run into a stopped one, so that it can be
// started again. It reports whether the record changed.
func (r *Record) Reopen() bool {
	if r.Status != StatusCompleted && r.Status != StatusFailed {
		return false
	}
	r.Status = StatusStopped
	return true
}
