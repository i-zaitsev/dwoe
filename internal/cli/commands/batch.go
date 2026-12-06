// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdBatch runs a group of workers using task-*.yaml files defined in the dir.
//
// The subcommand runs multiple tasks in separate workspaces. Each workspace is a standalone
// copy/checkout of the working repository. The command starts workers and waits for results.
// At the end of waiting, it reports the number of succeeded and failed workers.
//
// The loadConfig and ensureRepo are injected to enable dependency-free testing.
// The loadConfig function reads each task file from the dir and ensures they are valid.
// The ensureRepo function checks if the local repo configured in the task is ready for work.
type cmdBatch struct {
	dir        string
	loadConfig func(taskPath, dataDir string) (*task.Config, error)
	ensureRepo func(repoPath, userName, userEmail string) error
}

// newCmdBatch creates an instance of cmdBatch with injected dependencies.
// Test code creates cmdBatch directly to replace the real functionality with mocks.
func newCmdBatch() *cmdBatch {
	return &cmdBatch{
		loadConfig: loadTaskConfig,
		ensureRepo: workspace.EnsureRepoReady,
	}
}

// Name returns the name of a command.
func (c *cmdBatch) Name() string { return "batch" }
func (c *cmdBatch) Desc() string { return "Run all task files in parallel" }
func (c *cmdBatch) Args() string { return "<dir>" }

// Parse expects the arguments for the command.
// The batch command requires only a single positional parameter providing the dir with tasks.
func (c *cmdBatch) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	c.dir, err = cmd.RequiredArg(c, fs, "directory")
	if err != nil {
		return err
	}
	return nil
}

// Run launches multiple workers defined in the batch dir.
// Each worker is expected to implement a single task in the configured repository.
// At the moment, it is assumed that all tasks work on the same repository.
func (c *cmdBatch) Run(e *cli.Env) error {
	slog.Info("cli: batch", "dir", c.dir)

	taskFiles, err := discoverTasks(c.dir)
	if err != nil {
		return err
	}

	slog.Debug("cli: batch", "files", len(taskFiles))

	e.Print("batch: discovered %d task(s) in %s\n", len(taskFiles), c.dir)

	slog.Debug("cli: batch", "phase", "resolving source repo")
	sourceDir, err := c.resolveBatchRepo(taskFiles, e.DataDir(), e.SourceDir())
	if err != nil {
		return err
	}

	runner, err := e.Runner()
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	slog.Debug("cli: batch", "phase", "starting tasks")
	ids, started, notStarted := c.startAll(e, taskFiles)

	slog.Debug("cli: batch saving record", "dataDir", e.DataDir())
	relPaths := make([]string, len(taskFiles))
	for i, tf := range taskFiles {
		rel, errRel := filepath.Rel(c.dir, tf)
		if errRel != nil {
			rel = tf
		}
		relPaths[i] = rel
	}
	rec := batch.NewRecord(sourceDir, relPaths, ids)
	if errSave := batch.SaveRecord(e.DataDir(), rec); errSave != nil {
		return cmd.ScopedError(c, errSave)
	}

	e.Print("Batch ID: %s\n", rec.ID)

	errWait := c.waitAll(e, runner, started)
	if notStarted > 0 {
		return cmd.ScopedError(c, fmt.Errorf("%d of %d task(s) did not start", notStarted, len(taskFiles)))
	}
	return errWait
}

// resolveBatchRepo ensures that the repo used by each batch task is ready.
// It is assumed that all tasks in the batch use the same repo.
func (c *cmdBatch) resolveBatchRepo(taskFiles []string, dataDir, sourceDir string) (string, error) {
	var (
		repoPath string
		gitUser  task.GitUser
	)
	for _, taskFile := range taskFiles {
		cfg, err := c.loadConfig(taskFile, dataDir)
		if err != nil {
			return "", cmd.ScopedError(c, fmt.Errorf("task file %s: %w", taskFile, err))
		}
		cfg.EnsureSource(sourceDir)
		taskRepoPath := cfg.Source.LocalPath
		if cfg.Git != nil {
			gitUser.Name = cfg.Git.Name
			gitUser.Email = cfg.Git.Email
		}
		if repoPath == "" {
			repoPath = taskRepoPath
		} else if repoPath != taskRepoPath {
			return "", cmd.ScopedError(c, fmt.Errorf("subtask repo name mismatch: %s", taskRepoPath))
		}
	}
	if repoPath == "" {
		return "", cmd.ScopedError(c, errors.New("source repo is not found"))
	}
	errReady := c.ensureRepo(repoPath, gitUser.Name, gitUser.Email)
	if errReady != nil {
		return "", errReady
	}
	return repoPath, nil
}

// startAll starts all tasks defined in the dir.
// Each created workspace is started in a detached mode.
// The IDs of all tasks are returned in order, including done tasks, so the batch record
// stays aligned with the task files. The IDs of tasks that were actually started are
// returned separately. A task that fails to start is reported and counted, and the
// remaining tasks are still started.
func (c *cmdBatch) startAll(e *cli.Env, taskFiles []string) (ids, started []string, notStarted int) {
	slog.Debug("cli: batch", "phase", "start-all")
	for _, tf := range taskFiles {
		one := &cmdRun{taskPath: tf, detach: true}
		errRun := one.Run(e)
		switch {
		case errRun == nil:
			started = append(started, one.createdID)
		case !errors.Is(errRun, run.ErrWorkspaceDone):
			notStarted++
			e.Error("batch: %s: %v\n", tf, errRun)
		}
		ids = append(ids, one.createdID)
	}
	return ids, started, notStarted
}

// waitAll waits for all tasks to complete.
// The started tasks are running in detached mode. The waiting function creates a polling goroutine
// for each task. The goroutine blocks until the task completes. On interrupt, the tasks are stopped.
func (c *cmdBatch) waitAll(e *cli.Env, runner *run.Runner, ids []string) error {
	e.Print("\nWaiting for %d workspace(s)...\n", len(ids))

	type result struct {
		name   string
		status string
	}

	slog.Debug("cli: batch wait all", "total", len(ids))

	var wg sync.WaitGroup
	results := make([]result, len(ids))
	for idx, id := range ids {
		wg.Go(func() {
			ws, err := runner.Get(id)
			if err != nil {
				results[idx] = result{name: id, status: run.StatusFailed}
				return
			}
			exitCode, waitErr := runner.Wait(e.Context(), ws.ID)
			status := run.StatusCompleted
			if waitErr != nil || exitCode != 0 {
				status = run.StatusFailed
			}
			bgCtx := context.WithoutCancel(e.Context())
			if e.Context().Err() != nil {
				if errStop := runner.Stop(bgCtx, ws.ID, 30*time.Second); errStop != nil {
					slog.Warn("batch: stop on interrupt", "id", ws.ID, "err", errStop)
				}
			}
			if err := runner.Cleanup(bgCtx, ws.ID); err != nil {
				slog.Warn("batch: cleanup", "id", ws.ID, "err", err)
			}
			results[idx] = result{name: ws.Name, status: status}
			e.Print("  %-24s %s (exit %d)\n", ws.Name, status, exitCode)
		})
	}
	wg.Wait()

	completed, failed := 0, 0
	for _, r := range results {
		if r.status == run.StatusCompleted {
			completed++
		} else {
			failed++
		}
	}

	slog.Debug("cli: batch wait all", "completed", completed, "failed", failed)

	e.Print("\nSummary: %d total, %d completed, %d failed\n", len(results), completed, failed)

	if failed > 0 {
		return cmd.ScopedError(c, fmt.Errorf("%d of %d workspace(s) failed", failed, len(results)))
	}

	return nil
}

// discoverTasks walks dir recursively and returns all .yaml files found.
// The returned paths are sorted lexicographically.
func discoverTasks(dir string) ([]string, error) {
	var tasks []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".yaml") {
			return nil
		}
		tasks = append(tasks, path)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("batch: walk: %w", err)
	}
	if len(tasks) == 0 {
		return nil, fmt.Errorf("batch: no .yaml task files found in %s", dir)
	}
	sort.Strings(tasks)
	return tasks, nil
}
