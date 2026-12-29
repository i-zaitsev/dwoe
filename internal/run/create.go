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
	"path/filepath"
	"time"

	"github.com/i-zaitsev/dwoe/internal/namegen"
	"github.com/i-zaitsev/dwoe/internal/run/rundir"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/workspace"
)

// resumeStopTimeout bounds the stop of a running run before it is resumed.
const resumeStopTimeout = 30 * time.Second

// Create makes a new pending run of the task: it picks a free name, clones the
// source into the workspace, and stores the task, its prompt and spec files and
// the record.
// Nothing is left behind on failure.
func (r *Runner) Create(cfg *task.Config) (*Run, error) {
	slog.Info("run: create", "name", cfg.Name)
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("workspace: task config: %w", err)
	}
	name, err := r.freeName(cfg.Name)
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	cfg.Name = name

	rec := r.newRecord(name, r.now())
	err = r.populate(rec, cfg, func(dir string) (string, error) {
		if errFiles := storeTaskFiles(rec.Dir(), cfg, func(path string) string { return path }); errFiles != nil {
			return "", errFiles
		}
		return workspace.Prepare(workspace.Source{
			Dir:    cfg.Source.LocalPath,
			Repo:   cfg.Source.Repo,
			Branch: cfg.Source.Branch,
		}, dir, workspace.Author{Name: cfg.Git.Name, Email: cfg.Git.Email})
	})
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	return &Run{Record: rec, Task: cfg}, nil
}

// FindOrCreate returns the run to execute for the task. Unless the task asks
// to resume, it creates a new run. Otherwise it finds the run by name, stops
// it if it is still running, and reopens it. A completed run whose task has
// not changed is returned with Done set.
func (r *Runner) FindOrCreate(ctx context.Context, cfg *task.Config) (*Run, error) {
	if cfg.PolicyRequiresNew() {
		return r.Create(cfg)
	}
	if cfg.Name == "" {
		return nil, fmt.Errorf("workspace: %w", errContinueRequiresName)
	}
	found, err := r.GetByName(cfg.Name)
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	id := found.ID
	if errSettle := r.Settle(ctx, id); errSettle != nil {
		slog.Warn("run: settle before resume", "id", id, "err", errSettle)
	}

	rec, err := r.store.Load(id)
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	if rec.Status == StatusRunning {
		if errStop := r.Stop(ctx, id, resumeStopTimeout); errStop != nil {
			return nil, fmt.Errorf("workspace %q: stop: %w", rec.Name, errStop)
		}
		if errCleanup := r.Cleanup(ctx, id); errCleanup != nil {
			slog.Warn("run: cleanup after stop", "id", id, "err", errCleanup)
		}
	}

	run, err := r.load(id)
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	if run.Status == StatusCompleted && run.Dir().Done(run.Task) {
		run.Done = true
		return run, nil
	}
	errUpdate := r.store.Update(id, func(rec *Record) error {
		rec.Reopen()
		return nil
	})
	if errUpdate != nil {
		return nil, fmt.Errorf("workspace %q: save state: %w", run.Name, errUpdate)
	}
	return r.load(id)
}

// Refine creates a pending run that continues the work of the closed run
// parentNameOrID with a new prompt. The workspace of the child is a clone of
// the workspace of the parent and starts from the start commit of the parent.
// Its name is explicitName, or else the name of the parent, with a suffix when
// the name is taken.
func (r *Runner) Refine(ctx context.Context, parentNameOrID, prompt, explicitName string) (*Run, error) {
	if prompt == "" {
		return nil, errors.New("refine: prompt cannot be empty")
	}
	parent, err := r.ResolveClosed(ctx, parentNameOrID)
	if err != nil {
		return nil, fmt.Errorf("refine: %w", err)
	}

	cfg := *parent.Task
	agent := *parent.Task.Agent
	agent.TaskPrompt = prompt
	cfg.Agent = &agent
	cfg.Source.PromptFile = ""
	requested := parent.Name
	if explicitName != "" {
		requested = explicitName
	}
	if cfg.Name, err = r.freeName(requested); err != nil {
		return nil, fmt.Errorf("refine: %w", err)
	}

	rec := r.newRecord(cfg.Name, r.now())
	rec.ParentID = parent.ID
	err = r.populate(rec, &cfg, func(dir string) (string, error) {
		if errFiles := storeTaskFiles(rec.Dir(), &cfg, parent.Dir().TaskFile); errFiles != nil {
			return "", errFiles
		}
		return parent.BaseRev, workspace.CloneLocal(parent.Dir().Work(), dir)
	})
	if err != nil {
		return nil, fmt.Errorf("refine: %w", err)
	}
	return &Run{Record: rec, Task: &cfg}, nil
}

// freeName returns requested, or a variant of it, that no stored run uses.
func (r *Runner) freeName(requested string) (string, error) {
	records, err := r.store.List()
	if err != nil {
		return "", err
	}
	taken := make(map[string]bool, len(records))
	for _, rec := range records {
		taken[rec.Name] = true
	}
	return pickName(requested, taken, r.newName), nil
}

// newRecord returns a pending record with a new ID and its run directory under
// the data directory.
func (r *Runner) newRecord(name string, now time.Time) *Record {
	id := r.newID()
	return &Record{
		ID:        id,
		Name:      name,
		Status:    StatusPending,
		BasePath:  filepath.Join(r.dataDir, "workspaces", id),
		CreatedAt: &now,
	}
}

// populate creates the run directory of rec, fills its workspace with fill,
// which returns the base revision, and stores the task and the record. The
// directory is removed on failure.
func (r *Runner) populate(rec *Record, cfg *task.Config, fill func(workDir string) (string, error)) (err error) {
	if err = namegen.Validate("workspace name", rec.Name); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		if errRemove := rec.Dir().Remove(); errRemove != nil {
			slog.Error("run: remove dir", "err", errRemove)
		}
	}()

	if err = rec.Dir().Init(); err != nil {
		return err
	}
	if rec.BaseRev, err = fill(rec.Dir().Work()); err != nil {
		return err
	}
	if err = rec.Dir().SaveTask(cfg); err != nil {
		return fmt.Errorf("store config: %w", err)
	}
	if err = r.store.Save(rec); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	return nil
}

// storeTaskFiles copies the prompt and spec files of cfg, found with locate,
// into dir under their base names, and rewrites the paths in cfg to those
// names.
func storeTaskFiles(dir rundir.Dir, cfg *task.Config, locate func(string) string) error {
	for _, src := range []*string{&cfg.Source.PromptFile, &cfg.Source.SpecFile} {
		if *src == "" {
			continue
		}
		data, err := os.ReadFile(locate(*src))
		if err != nil {
			return fmt.Errorf("read %s: %w", *src, err)
		}
		base := filepath.Base(*src)
		dst := dir.TaskFile(base)
		if err = os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err = os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		*src = base
	}
	return nil
}
