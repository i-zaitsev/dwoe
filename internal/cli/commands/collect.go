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
	"strings"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/cli/batchinfo"
	"github.com/i-zaitsev/dwoe/internal/namegen"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdCollect copies the files of closed runs into new folders.
//
// It copies a single run (by name or id) or all runs of a batch (by batch
// id). Each run becomes a new folder named after the run in the output
// directory, with every file of its workspace but the .git entries. It runs
// no git, needs no runtime and removes nothing.
type cmdCollect struct {
	nameOrID string
	batchID  string
	dir      string
}

// Name returns the subcommand name.
func (c *cmdCollect) Name() string { return "collect" }
func (c *cmdCollect) Desc() string { return "Copy the files of a run into a new folder" }
func (c *cmdCollect) Args() string { return "[--dir DIR] <name|id> | --batch ID" }

// Parse expects exactly one workspace name or id, or a batch id and no name.
func (c *cmdCollect) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.dir, "dir", ".", "directory of the new folder")
	fs.StringVar(&c.batchID, "batch", "", "copy all runs of a batch")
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

// Run copies a single run or all runs of a batch.
func (c *cmdCollect) Run(e *cli.Env) error {
	if c.batchID != "" {
		return c.runBatch(e)
	}
	return c.runSingle(e)
}

// runSingle copies the files of one closed run.
func (c *cmdCollect) runSingle(e *cli.Env) error {
	slog.Info("cli: collect-single", "nameOrID", c.nameOrID, "dir", c.dir)

	_, ws, err := viewRun(c, e, c.nameOrID)
	if err != nil {
		return err
	}

	n, err := c.copy(e, ws)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if n == 0 {
		e.Print("No files in workspace %s: %s is empty.\n", ws.Name, c.target(ws.Name))
		return nil
	}
	e.Print("Copied %d file(s) of %s to %s\n", n, ws.Name, c.target(ws.Name))
	return nil
}

// runBatch copies the files of each run of a batch, one after another. A
// run that fails is reported, and the others go on.
func (c *cmdCollect) runBatch(e *cli.Env) error {
	slog.Info("cli: collect-batch", "batchID", c.batchID, "dir", c.dir)

	rec, err := batch.LoadRecord(e.DataDir(), c.batchID)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	results := batchinfo.Collect(e, rec, func(ws *run.Run) (int, error) { return c.copy(e, ws) })

	e.Print("Copies of batch %s:\n", rec.ID)
	copied, failed := batchinfo.Report(e, results, "file(s)", "no files")
	e.Print("\nCopied %d of %d into %s\n", copied, len(results), c.dir)

	if failed > 0 {
		return cmd.ScopedError(c, fmt.Errorf("%d of %d run(s) were not copied", failed, len(results)))
	}
	return nil
}

// copy checks that ws can be copied, makes its new folder and copies the
// files of its workspace into it. It returns the number of files copied.
func (c *cmdCollect) copy(e *cli.Env, ws *run.Run) (int, error) {
	if err := closed(ws); err != nil {
		return 0, err
	}
	if err := namegen.Validate("workspace name", ws.Name); err != nil {
		return 0, err
	}
	target := c.target(ws.Name)
	inside, err := within(e.DataDir(), target)
	if err != nil {
		return 0, err
	}
	if inside {
		return 0, fmt.Errorf("the target %s is inside the dwoe data directory", target)
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return 0, err
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, &collectExistsError{target: target}
		}
		return 0, err
	}
	n, err := workspace.CopyDir(ws.Dir().Work(), target, workspace.CopyOpts{Ignore: []string{".git"}})
	if err != nil {
		return n, &copyFailedError{name: ws.Name, target: target, n: n, err: err}
	}
	return n, nil
}

// target returns the new folder of the run name, shown from the current
// folder when DIR is relative.
func (c *cmdCollect) target(name string) string {
	target := filepath.Join(c.dir, name)
	if filepath.IsAbs(target) || target == ".." || strings.HasPrefix(target, ".."+string(filepath.Separator)) {
		return target
	}
	return "." + string(filepath.Separator) + target
}

// within reports whether path is dir or lies under it.
func within(dir, path string) (bool, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(absDir, absPath)
	if err != nil {
		return false, err
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

// collectExistsError is returned when the new folder of a run exists.
type collectExistsError struct {
	target string
}

func (e *collectExistsError) Error() string {
	return e.target + " exists. Nothing written. Move it away or pass --dir."
}

// copyFailedError is returned when a copy stops midway. What was copied
// stays in target.
type copyFailedError struct {
	name   string
	target string
	n      int
	err    error
}

func (e *copyFailedError) Error() string {
	return fmt.Sprintf("the copy of %s failed: %v\n%s holds the %d file(s) copied so far. "+
		"Nothing was removed: move it away before the next try.", e.name, e.err, e.target, e.n)
}

func (e *copyFailedError) Unwrap() error { return e.err }
