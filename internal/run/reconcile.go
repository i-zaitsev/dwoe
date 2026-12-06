// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// Settle records the outcome of the run id if it has finished without being
// recorded: from the exit code in the run directory or, failing that, from the
// sandbox. A run whose sandbox is gone is marked failed. A run that is still
// running, or whose sandbox cannot be asked, is left alone, and so is a run
// that was closed or started again in the meantime.
func (r *Runner) Settle(ctx context.Context, id string) error {
	rec, err := r.store.Load(id)
	if err != nil {
		return fmt.Errorf("settle: %w", err)
	}
	exit := rec.Dir().Exit()
	act, code, errAsk := decide(rec.Status, exit, func() (sandbox.Status, error) {
		if rec.Sandbox == "" {
			return sandbox.Status{}, sandbox.ErrNotFound
		}
		return r.rt.Status(ctx, rec.Sandbox)
	})
	if errAsk != nil {
		return fmt.Errorf("settle: %w", errAsk)
	}

	now := time.Now()
	switch act {
	case actFinish:
		slog.Info("run: settle finished", "id", id, "code", code)
		at := now
		if exit != nil {
			at = exit.At
		}
		finished, errFinish := r.finish(rec, code, at)
		if errFinish != nil {
			return fmt.Errorf("settle: %w", errFinish)
		}
		if !finished {
			return nil
		}
		return r.Cleanup(ctx, id)
	case actLose:
		slog.Warn("run: settle lost", "id", id)
		return r.store.Update(id, func(cur *Record) error {
			if sameStart(cur, rec) && cur.Lose(now) {
				cur.Sandbox = ""
			}
			return nil
		})
	case actNone:
		return nil
	}
	return nil
}

// SettleAll settles every run recorded as running and returns their records
// afterwards, sorted by name.
func (r *Runner) SettleAll(ctx context.Context) ([]*Record, error) {
	records, err := r.store.List()
	if err != nil {
		return nil, fmt.Errorf("settle: %w", err)
	}
	var (
		settled []*Record
		errs    []error
	)
	for _, rec := range records {
		if rec.Status != StatusRunning {
			continue
		}
		errs = append(errs, r.Settle(ctx, rec.ID))
		after, errLoad := r.store.Load(rec.ID)
		if errLoad != nil {
			errs = append(errs, errLoad)
			continue
		}
		settled = append(settled, after)
	}
	slices.SortFunc(settled, func(a, b *Record) int { return strings.Compare(a.Name, b.Name) })
	return settled, errors.Join(errs...)
}

// ResolveClosed returns the run nameOrID after settling it. It fails if the
// run is still pending or running.
func (r *Runner) ResolveClosed(ctx context.Context, nameOrID string) (*Run, error) {
	found, err := r.Resolve(nameOrID)
	if err != nil {
		return nil, err
	}
	if errSettle := r.Settle(ctx, found.ID); errSettle != nil {
		slog.Warn("run: settle", "id", found.ID, "err", errSettle)
	}
	run, err := r.load(found.ID)
	if err != nil {
		return nil, err
	}
	if !run.Closed() {
		return nil, fmt.Errorf("workspace %s is still %s", run.Name, run.Status)
	}
	return run, nil
}
