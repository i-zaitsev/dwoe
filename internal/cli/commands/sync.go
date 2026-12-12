// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"log/slog"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdSync records the outcome of finished workspaces.
type cmdSync struct {
	nameOrID string
}

// Name returns the subcommand name.
func (c *cmdSync) Name() string { return "sync" }
func (c *cmdSync) Desc() string { return "Record the outcome of finished workspaces" }
func (c *cmdSync) Args() string { return "[name|id]" }

// Parse reads the optional name or ID of the workspace to sync.
func (c *cmdSync) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	if err := fs.Parse(args); err != nil {
		return cmd.ScopedError(c, err)
	}
	c.nameOrID = fs.Arg(0)
	return nil
}

// Run records the outcome of the named workspace, or of every workspace
// recorded as running when no name is given.
func (c *cmdSync) Run(e *cli.Env) error {
	slog.Info("cli: sync", "nameOrID", c.nameOrID)

	if c.nameOrID == "" {
		return c.syncAll(e)
	}

	runner, ws, err := resolveRun(c, e, c.nameOrID)
	if err != nil {
		return err
	}
	if err = runner.Settle(e.Context(), ws.ID); err != nil {
		return cmd.ScopedError(c, err)
	}
	ws, err = runner.Get(ws.ID)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	e.Print("Workspace %s: %s\n", ws.Name, ws.Status)
	return nil
}

// syncAll settles every workspace recorded as running and prints their status.
func (c *cmdSync) syncAll(e *cli.Env) error {
	runner, err := e.Runner()
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	settled, err := runner.SettleAll(e.Context())
	if len(settled) == 0 && err == nil {
		e.Print("No running workspaces.\n")
		return nil
	}
	e.Print("Synced %d workspace(s):\n", len(settled))
	for _, rec := range settled {
		e.Print("  %-24s %s\n", rec.Name, rec.Status)
	}
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	return nil
}
