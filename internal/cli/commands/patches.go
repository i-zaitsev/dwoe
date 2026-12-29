// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/cli/batchinfo"
	"github.com/i-zaitsev/dwoe/internal/namegen"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/pkg/cmd"
)

// defaultPatchesDir is where patches writes when no directory is given.
const defaultPatchesDir = "patches"

// cmdPatches writes the commits of closed runs as patch series.
//
// It exports a single run (by name or id) or all runs of a batch (by batch
// id). Each run becomes a new folder named after the run in the output
// directory, with one patch file per commit, or one new mbox file with the
// mbox flag. An existing folder or file is never touched. The command only
// reads the runs and needs no runtime. Applying a series, for example with
// git am, is left to the user.
type cmdPatches struct {
	nameOrID string
	batchID  string
	dir      string
	mbox     bool
}

// Name returns the subcommand name.
func (c *cmdPatches) Name() string { return "patches" }
func (c *cmdPatches) Desc() string { return "Write the commits of a run as patch files" }
func (c *cmdPatches) Args() string { return "[--dir DIR] [--mbox] <name|id> | --batch ID" }

// Parse expects the arguments for the subcommand: exactly one workspace name
// or id, or a batch id and no name.
func (c *cmdPatches) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.dir, "dir", defaultPatchesDir, "output directory for the patch series")
	fs.BoolVar(&c.mbox, "mbox", false, "write each series as one mbox file")
	fs.StringVar(&c.batchID, "batch", "", "export all runs of a batch")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if c.batchID != "" {
		if fs.NArg() > 0 {
			return cmd.ScopedError(c, errors.New("a name and --batch cannot go together"))
		}
		return nil
	}
	c.nameOrID, err = oneArg(c, fs, "name or id")
	return err
}

// Run exports a single run or all runs of a batch.
func (c *cmdPatches) Run(e *cli.Env) error {
	if c.batchID != "" {
		return c.runBatch(e)
	}
	return c.runSingle(e)
}

// runSingle writes the series of one closed run and prints how to apply it.
func (c *cmdPatches) runSingle(e *cli.Env) error {
	slog.Info("cli: patches-single", "nameOrID", c.nameOrID, "dir", c.dir, "mbox", c.mbox)

	_, ws, err := viewRun(c, e, c.nameOrID)
	if err != nil {
		return err
	}

	n, err := c.export(ws)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if n == 0 {
		e.Print("No commits in workspace %s.\n", ws.Name)
		return nil
	}

	e.Print("Wrote %d patch(es) of %s to %s\n", n, ws.Name, c.target(ws.Name))
	e.Print("Apply with: git am %s\n", c.applyArg(ws.Name))
	e.Print("Only commits are exported. For files that were not committed: %s collect %s\n", cli.Prog, ws.Name)
	return nil
}

// runBatch writes the series of each run of a batch, one after another. A
// run that fails is reported, and the others go on.
func (c *cmdPatches) runBatch(e *cli.Env) error {
	slog.Info("cli: patches-batch", "batchID", c.batchID, "dir", c.dir, "mbox", c.mbox)

	rec, err := batch.LoadRecord(e.DataDir(), c.batchID)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	results := batchinfo.Collect(e, rec, c.export)

	e.Print("Patches of batch %s:\n", rec.ID)
	written, failed := batchinfo.Report(e, results, "patch(es)", "no commits")
	e.Print("\nWrote %d of %d into %s\n", written, len(results), c.dir)
	e.Print("Only commits are exported. For files that were not committed: %s collect --batch %s\n", cli.Prog, rec.ID)

	if failed > 0 {
		return cmd.ScopedError(c, fmt.Errorf("%d of %d run(s) were not written", failed, len(results)))
	}
	return nil
}

// export checks that ws can be exported, writes its series and returns the
// number of its patches.
func (c *cmdPatches) export(ws *run.Run) (int, error) {
	if err := closed(ws); err != nil {
		return 0, err
	}
	if err := namegen.Validate("workspace name", ws.Name); err != nil {
		return 0, err
	}
	target := c.target(ws.Name)
	var (
		n   int
		err error
	)
	if c.mbox {
		n, err = workspace.ExportMbox(ws.Dir().Work(), ws.BaseRev, target)
	} else {
		n, err = workspace.ExportPatches(ws.Dir().Work(), ws.BaseRev, target)
	}
	return n, explainExport(ws.Name, target, err)
}

// closed returns an error unless ws is stopped, completed or failed.
func closed(ws *run.Run) error {
	switch {
	case ws.Closed():
		return nil
	case ws.Status == run.StatusPending:
		return fmt.Errorf("workspace %s has not run yet", ws.Name)
	default:
		return fmt.Errorf("workspace %s is still running: wait for it, or run %s stop %s", ws.Name, cli.Prog, ws.Name)
	}
}

// explainExport returns the error of an export of the run name into target
// as the user reads it, with what to do instead.
func explainExport(name, target string, err error) error {
	take := fmt.Sprintf("\nTake the files instead: %s collect %s", cli.Prog, name)
	var readErr *workspace.ReadError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &readErr):
		return fmt.Errorf("cannot read the commits of %s: %w%s", name, readErr.Err, take)
	case errors.Is(err, workspace.ErrNoStart):
		return fmt.Errorf("the history of %s no longer contains its start commit%s", name, take)
	case errors.Is(err, workspace.ErrMerge):
		return fmt.Errorf("the history of %s has a merge commit: a patch series cannot carry it.%s", name, take)
	case errors.Is(err, os.ErrExist):
		return &existsError{target: target}
	}
	return err
}

// target returns the folder or the mbox file of the series of the run name.
func (c *cmdPatches) target(name string) string {
	if c.mbox {
		return filepath.Join(c.dir, name+".mbox")
	}
	return filepath.Join(c.dir, name)
}

// applyArg returns what to pass to git am for the series of the run name.
func (c *cmdPatches) applyArg(name string) string {
	if c.mbox {
		return c.target(name)
	}
	return filepath.Join(c.target(name), "*.patch")
}

// existsError is returned when the target of an export exists.
type existsError struct {
	target string
}

func (e *existsError) Error() string {
	return e.target + " exists. Nothing written. Move it away or pass another --dir."
}
