// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"fmt"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/pkg/cmd"
)

// loadTaskConfig reads the global config from dataDir and uses it to fill the gaps
// in the task configuration read from taskPath.
func loadTaskConfig(taskPath, dataDir string, opts ...task.Opt) (*task.Config, error) {
	global, err := task.LoadGlobal(dataDir)
	if err != nil {
		return nil, fmt.Errorf("load global config: %w", err)
	}
	return task.Load(taskPath, global, opts...)
}

// viewRun resolves the named run for reading. It never talks to the runtime.
func viewRun(c cli.Command, e *cli.Env, nameOrID string) (*run.Viewer, *run.Run, error) {
	viewer := e.Viewer()
	r, err := viewer.Resolve(nameOrID)
	if err != nil {
		return nil, nil, cmd.ScopedError(c, err)
	}
	return viewer, r, nil
}

// resolveRun creates a runner from the env and resolves the named run,
// returning an error if either step fails.
func resolveRun(c cli.Command, e *cli.Env, nameOrID string) (*run.Runner, *run.Run, error) {
	runner, err := e.Runner()
	if err != nil {
		return nil, nil, cmd.ScopedError(c, err)
	}
	r, err := runner.Resolve(nameOrID)
	if err != nil {
		return nil, nil, cmd.ScopedError(c, err)
	}
	return runner, r, nil
}

// resolveClosedRun creates a runner from the env and resolves a run that is no longer active.
// A run that has finished but is still recorded as running is settled first.
func resolveClosedRun(c cli.Command, e *cli.Env, nameOrID string) (*run.Run, error) {
	runner, err := e.Runner()
	if err != nil {
		return nil, cmd.ScopedError(c, err)
	}
	r, err := runner.ResolveClosed(e.Context(), nameOrID)
	if err != nil {
		return nil, cmd.ScopedError(c, err)
	}
	return r, nil
}

// applyTaskOverrides applies global env overrides (no-proxy and task name) to taskCfg,
// preferring name over the env task name.
func applyTaskOverrides(e *cli.Env, taskCfg *task.Config, name string) {
	if e.NoProxy() {
		taskCfg.NoProxy = true
	}
	if name != "" {
		taskCfg.Name = name
	} else if e.TaskName() != "" {
		taskCfg.Name = e.TaskName()
	}
}
