// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/cli/batchinfo"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/pkg/cmd"
)

// defaultCollectDir is where collect writes when no directory is given.
const defaultCollectDir = "patches"

// cmdCollect writes the commits of finished workspaces as patch series.
//
// It collects a single workspace (by name or id) or all workspaces of a batch
// (by batch id). Each workspace becomes one series in the output directory: a
// subdirectory with one patch file per commit, or one mbox file with the mbox
// flag. The command only reads the workspaces. Applying a series, for example
// with git am, is left to the user.
type cmdCollect struct {
	nameOrID string
	batchID  string
	dir      string
	mbox     bool
}

// Name returns the subcommand name.
func (c *cmdCollect) Name() string { return "collect" }
func (c *cmdCollect) Desc() string { return "Collect commits as patch series" }
func (c *cmdCollect) Args() string { return "[--dir DIR] [--mbox] <name|id> | --batch ID" }

// Parse expects the arguments for the subcommand.
// A workspace name or id is required unless a batch id is given.
func (c *cmdCollect) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.dir, "dir", defaultCollectDir, "output directory for the patch series")
	fs.BoolVar(&c.mbox, "mbox", false, "write each series as one mbox file")
	fs.StringVar(&c.batchID, "batch", "", "collect all workspaces from a batch")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if c.batchID != "" {
		return nil
	}
	c.nameOrID, err = cmd.RequiredArg(c, fs, "name or id")
	if err != nil {
		return err
	}
	return nil
}

// Run collects a single workspace or all workspaces of a batch.
func (c *cmdCollect) Run(e *cli.Env) error {
	if c.batchID != "" {
		return c.runBatch(e)
	}
	return c.runSingle(e)
}

// runSingle writes the series of one finished workspace and prints how to
// apply it.
func (c *cmdCollect) runSingle(e *cli.Env) error {
	slog.Info("cli: collect-single", "nameOrID", c.nameOrID, "dir", c.dir, "mbox", c.mbox)

	ws, err := resolveClosedRun(c, e, c.nameOrID)
	if err != nil {
		return err
	}

	n, err := c.export(ws, ws.Name)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if n == 0 {
		e.Print("No commits to collect from workspace %s.\n", ws.Name)
		return nil
	}

	e.Print("Collected %d patch(es) from %s\n", n, ws.Name)
	e.Print("Apply with: git am %s\n", c.target(ws.Name))
	return nil
}

// runBatch writes one series per workspace of a batch. The workspaces are
// collected in parallel: each one is only read, and each series has its own
// place in the output directory.
func (c *cmdCollect) runBatch(e *cli.Env) error {
	slog.Info("cli: collect-batch", "batchID", c.batchID, "dir", c.dir, "mbox", c.mbox)

	rec, err := batch.LoadRecord(e.DataDir(), c.batchID)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	e.Print("Started collecting workspaces:\n")

	results, err := batchinfo.Collect(e, rec, func(ws *run.Run, entry batch.Entry) (int, error) {
		return c.export(ws, entry.Name())
	})
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	ok, failed := batchinfo.Report(e, results, "patch(es)")

	e.Print("\nCollected %d/%d workspaces into %s\n", ok, len(results), c.dir)

	if failed > 0 {
		return cmd.ScopedError(c, fmt.Errorf("%d workspace(s) failed", failed))
	}

	return nil
}

// export writes the series of ws under the given name and returns the number
// of its patches.
func (c *cmdCollect) export(ws *run.Run, series string) (int, error) {
	if c.mbox {
		return workspace.ExportMbox(ws.Dir().Work(), ws.BaseRev, filepath.Join(c.dir, series+".mbox"))
	}
	return workspace.ExportPatches(ws.Dir().Work(), ws.BaseRev, filepath.Join(c.dir, series))
}

// target returns what to pass to git am for the series: its mbox file or the
// patch files of its directory.
func (c *cmdCollect) target(series string) string {
	if c.mbox {
		return filepath.Join(c.dir, series+".mbox")
	}
	return filepath.Join(c.dir, series, "*.patch")
}
