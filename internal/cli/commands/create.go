// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"fmt"
	"log/slog"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdCreate creates a new workspace.
// The workspace is not started. Only the metadata and related files are created/copied.
// Use commands.cmdStart to start the workspace.
type cmdCreate struct {
	taskPath string
	name     string
}

// Name returns the subcommand name.
func (c *cmdCreate) Name() string { return "create" }
func (c *cmdCreate) Desc() string { return "Create workspace from config" }
func (c *cmdCreate) Args() string { return "<task.yaml>" }

// Parse expects the arguments for the subcommand.
// The subcommand requires a task file as the first argument.
// The optional --name flag overrides the workspace name from the task file.
func (c *cmdCreate) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.name, "name", "", "override workspace name")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	c.taskPath, err = cmd.RequiredArg(c, fs, "task file")
	if err != nil {
		return err
	}
	return nil
}

// Run creates or resumes the workspace from the task config.
// It starts in the pending state.
func (c *cmdCreate) Run(e *cli.Env) error {
	slog.Info("cli: create", "taskPath", c.taskPath, "name", c.name)

	taskCfg, err := loadTaskConfig(c.taskPath, e.DataDir(), task.WithProvider(e.Provider()))
	if err != nil {
		return cmd.ScopedError(c, fmt.Errorf("load config: %w", err))
	}
	applyTaskOverrides(e, taskCfg, c.name)

	runner, err := e.Runner()
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	ws, err := runner.FindOrCreate(e.Context(), taskCfg)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if ws.Done {
		e.Print("Workspace already done: %s\n", ws.Name)
		e.Print("- ID: %s\n", ws.ID)
		e.Print("- Path: %s\n", ws.BasePath)
		e.Print("Delete the sentinel file to force resume:\n%s\n", ws.Dir().DoneFile())
		return run.ErrWorkspaceDone
	}

	var verb string
	if taskCfg.PolicyRequiresNew() {
		verb = "created"
	} else {
		verb = "resumed"
	}

	slog.Info("workspace run", "name", ws.Name, "id", ws.ID, "verb", verb)

	e.Print("Workspace %s: %s\n", verb, ws.Name)
	e.Print("- ID: %s\n", ws.ID)
	if taskCfg.PolicyRequiresNew() {
		printStartsFrom(e, ws)
	}
	e.Print("- Status: %s\n", ws.Status)
	e.Print("- Path: %s\n", ws.BasePath)
	e.Print("Run '%s start %s' to start the task.\n", cli.Prog, ws.Name)

	return nil
}
