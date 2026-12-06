// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"fmt"
	"log/slog"
	"sync"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/cli/batchinfo"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdCollect applies commits from a workspace into a target repo.
//
// The commits from a completed workspace are applied as patches onto a new branch in a target git
// repository. Supports a single task/workspace (by name/id)
// or a batch of tasks (by batch id). Each task is expected to work on a
// separate branch, which is applied to the target repository.
//
// See commands.cmdPatches for a more granular approach that collects the
// work as a list of patch files.
//
// The collect function is injected to enable dependency-free testing.
type cmdCollect struct {
	nameOrID string
	repo     string
	branch   string
	batchID  string
	collect  func(workspaceDir, base, targetRepo, branch string) (int, error)
}

// newCmdCollect creates a new cmdCollect.
// Test code creates cmdCollect directly to replace the collect function with a mock.
func newCmdCollect() *cmdCollect {
	return &cmdCollect{collect: workspace.Collect}
}

// Name returns the subcommand name.
func (c *cmdCollect) Name() string { return "collect" }
func (c *cmdCollect) Desc() string { return "Collect commits into a repo branch" }
func (c *cmdCollect) Args() string { return "<name|id> [--batch ID]" }

// Parse parses the subcommand arguments.
// Requires repo and branch for a single mode, or batch for batch mode.
// The repo mode takes a single branch from a worker.
// The batch mode locates the previously executed batch tasks and collects all the branches from there.
func (c *cmdCollect) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.repo, "repo", "", "path to target git repository")
	fs.StringVar(&c.branch, "branch", "", "branch name to create")
	fs.StringVar(&c.batchID, "batch", "", "collect all workspaces from a batch")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if c.batchID != "" {
		return nil
	}
	if c.repo == "" {
		return cmd.ScopedError(c, fmt.Errorf("flag: %w", cmd.ArgMissing("--repo")))
	}
	if c.branch == "" {
		return cmd.ScopedError(c, fmt.Errorf("flag: %w", cmd.ArgMissing("--branch")))
	}
	nameOrID, err := cmd.RequiredArg(c, fs, "name or id")
	if err != nil {
		return err
	}
	c.nameOrID = nameOrID
	return nil
}

// Run collects commits from a single workspace or from all workspaces in a batch.
func (c *cmdCollect) Run(e *cli.Env) error {
	if c.batchID != "" {
		return c.runBatch(e)
	}
	return c.runSingle(e)
}

// runSingle collects results from a single worker.
// The commits are collected as a new branch in the target repository.
func (c *cmdCollect) runSingle(e *cli.Env) error {
	slog.Info("cli: collect-single", "nameOrID", c.nameOrID, "repo", c.repo, "branch", c.branch)

	ws, err := resolveClosedRun(c, e, c.nameOrID)
	if err != nil {
		return err
	}

	n, err := c.collect(ws.Dir().Work(), ws.BaseRev, c.repo, c.branch)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if n == 0 {
		e.Print("No commits to collect from workspace %s.\n", ws.Name)
	} else {
		e.Print("Collected %d commit(s) from %s into branch %s\n", n, ws.Name, c.branch)
	}

	return nil
}

// runBatch collects results from all workspaces in a batch.
// Each result is collected as a new branch in the target repository.
// Note that the command does not attempt to merge commits. They are simply added to the target.
func (c *cmdCollect) runBatch(e *cli.Env) error {
	slog.Info("cli: collect-batch", "batchID", c.batchID)

	rec, err := batch.LoadRecord(e.DataDir(), c.batchID)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	e.Print("Started collecting workspaces:\n")

	var mu sync.Mutex
	results, err := batchinfo.Collect(e, rec, func(ws *run.Run, entry batch.Entry) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return c.collect(ws.Dir().Work(), ws.BaseRev, rec.SourceDir, entry.Branch)
	})
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	ok, failed := batchinfo.Report(e, results, "commit(s)")

	e.Print("\nCollected %d/%d workspaces into %s\n", ok, len(results), rec.SourceDir)

	if failed > 0 {
		return cmd.ScopedError(c, fmt.Errorf("%d workspace(s) failed", failed))
	}

	return nil
}
