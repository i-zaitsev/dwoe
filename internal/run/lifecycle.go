// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// DestroyOpts sets the options of [Runner.Destroy].
type DestroyOpts struct {
	KeepDir bool
}

// Start executes the pending or stopped run id in a sandbox and marks it
// running. The sandbox is removed again if the record cannot be saved.
func (r *Runner) Start(ctx context.Context, id string) error {
	slog.Info("run: start", "id", id)
	run, err := r.load(id)
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	if run.Status != StatusPending && run.Status != StatusStopped {
		return fmt.Errorf("start: invalid status %q", run.Status)
	}
	spec, err := run.SandboxSpec(os.Getenv)
	if err != nil {
		return fmt.Errorf("start: %w", err)
	}
	if err = run.Dir().ClearExit(); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	if err = r.rt.Start(ctx, spec); err != nil {
		return fmt.Errorf("start: %w", err)
	}

	now := r.now()
	errUpdate := r.store.Update(id, func(rec *Record) error {
		return rec.Start(spec.Name, r.rt.Name(), now)
	})
	if errUpdate != nil {
		if errRemove := r.rt.Remove(context.WithoutCancel(ctx), spec.Name); errRemove != nil {
			slog.Warn("run: remove sandbox after failed start", "id", id, "err", errRemove)
		}
		return fmt.Errorf("start: save state: %w", errUpdate)
	}
	return nil
}

// Stop marks the run id stopped and stops its sandbox. The run is marked
// first, so that the exit of the stopped sandbox is not recorded as a failure.
// A run that has already written its exit code is settled instead. A stopped
// run is stopped again, in case an earlier stop of its sandbox failed. Other
// runs are left as they are.
func (r *Runner) Stop(ctx context.Context, id string, timeout time.Duration) error {
	slog.Info("run: stop", "id", id)
	rec, err := r.store.Load(id)
	if err != nil {
		return fmt.Errorf("stop: %w", err)
	}
	if rec.Status != StatusRunning && rec.Status != StatusStopped {
		return nil
	}
	if rec.Status == StatusRunning && rec.Dir().Exit() != nil {
		return r.Settle(ctx, id)
	}

	now := r.now()
	errUpdate := r.store.Update(id, func(rec *Record) error {
		rec.Stop(now)
		return nil
	})
	if errUpdate != nil {
		return fmt.Errorf("stop: save state: %w", errUpdate)
	}
	if rec.Sandbox == "" {
		return nil
	}
	errStop := r.rt.Stop(ctx, rec.Sandbox, timeout)
	if errStop != nil && !errors.Is(errStop, sandbox.ErrNotFound) {
		return fmt.Errorf("stop: %w", errStop)
	}
	return nil
}

// Wait blocks until the sandbox of the run id exits, records the outcome, and
// returns the exit code. For a run that is no longer running it returns the
// stored exit code or an error if none was recorded. A run whose sandbox is
// gone is settled first, so an exit code left in the run directory counts.
func (r *Runner) Wait(ctx context.Context, id string) (int, error) {
	slog.Info("run: wait", "id", id)
	rec, err := r.store.Load(id)
	if err != nil {
		return 0, fmt.Errorf("wait: %w", err)
	}
	if rec.Status != StatusRunning || rec.Sandbox == "" {
		return storedExit(rec)
	}

	code, err := r.rt.Wait(ctx, rec.Sandbox)
	if errors.Is(err, sandbox.ErrNotFound) {
		if errSettle := r.Settle(ctx, id); errSettle != nil {
			slog.Warn("run: settle after wait", "id", id, "err", errSettle)
		}
		if stored, errLoad := r.store.Load(id); errLoad == nil {
			return storedExit(stored)
		}
	}
	if err != nil {
		return 0, fmt.Errorf("wait: %w", err)
	}
	if _, errFinish := r.finish(rec, code, r.now()); errFinish != nil {
		slog.Error("run: save finished state", "id", id, "err", errFinish)
	}
	return code, nil
}

// Cleanup removes the sandbox of the run id and keeps the record and the run
// directory. A run that is recorded as running keeps its sandbox.
func (r *Runner) Cleanup(ctx context.Context, id string) error {
	slog.Info("run: cleanup", "id", id)
	rec, err := r.store.Load(id)
	if err != nil {
		return fmt.Errorf("cleanup: %w", err)
	}
	if rec.Sandbox == "" || rec.Status == StatusRunning {
		return nil
	}
	if err = r.rt.Remove(ctx, rec.Sandbox); err != nil {
		return fmt.Errorf("cleanup: %w", err)
	}
	errUpdate := r.store.Update(id, func(cur *Record) error {
		if cur.Status != StatusRunning {
			cur.Sandbox = ""
		}
		return nil
	})
	if errUpdate != nil {
		return fmt.Errorf("cleanup: save state: %w", errUpdate)
	}
	return nil
}

// Destroy removes the sandbox, the record and, unless opts.KeepDir is set, the
// run directory of the run id. If the sandbox cannot be removed, the record
// and the directory are kept.
func (r *Runner) Destroy(ctx context.Context, id string, opts DestroyOpts) error {
	slog.Info("run: destroy", "id", id, "keep_dir", opts.KeepDir)
	rec, err := r.store.Load(id)
	if err != nil {
		return fmt.Errorf("destroy: %w", err)
	}
	if rec.Sandbox != "" {
		if err = r.rt.Remove(ctx, rec.Sandbox); err != nil {
			return fmt.Errorf("destroy: %w", err)
		}
	}
	if err = r.store.Delete(id); err != nil {
		return fmt.Errorf("destroy: %w", err)
	}
	if opts.KeepDir {
		return nil
	}
	if err = rec.Dir().Remove(); err != nil {
		return fmt.Errorf("destroy: %w", err)
	}
	return nil
}

// storedExit returns the exit code recorded in rec, or an error if there is
// none.
func storedExit(rec *Record) (int, error) {
	if rec.ExitCode == nil {
		return 0, fmt.Errorf("wait: workspace %s is %s without an exit code", rec.Name, rec.Status)
	}
	return *rec.ExitCode, nil
}
