// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"bufio"
	"context"
	"errors"
	"log/slog"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdLogs prints the stored log of a workspace.
//
// With the follow flag, the command keeps following the log until the run is
// closed or the context is cancelled.
type cmdLogs struct {
	nameOrID string
	follow   bool
}

// Name returns the subcommand name.
func (c *cmdLogs) Name() string { return "logs" }
func (c *cmdLogs) Desc() string { return "Show workspace logs" }
func (c *cmdLogs) Args() string { return "<name|id>" }

// Parse expects the arguments for the subcommand.
// Requires a workspace name or ID as a positional argument. The follow flag
// controls whether to follow logs continuously.
func (c *cmdLogs) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.BoolVar(&c.follow, "follow", false, "follow the logs from container")
	fs.BoolVar(&c.follow, "f", false, "follow the logs from container")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	c.nameOrID, err = cmd.RequiredArg(c, fs, "name or id")
	if err != nil {
		return err
	}
	return nil
}

func (c *cmdLogs) Run(e *cli.Env) error {
	slog.Info("cli: logs", "nameOrID", c.nameOrID, "follow", c.follow)

	viewer, ws, err := viewRun(c, e, c.nameOrID)
	if err != nil {
		return err
	}

	logs, err := viewer.Logs(e.Context(), ws.ID, c.follow)
	if err != nil {
		if ws.Status == run.StatusCompleted || ws.Status == run.StatusFailed {
			return cmd.ScopedError(c, errors.New("workspace destroyed, logs unavailable"))
		}
		return err
	}
	defer logs.Close()

	ctx := e.Context()
	stop := context.AfterFunc(ctx, func() { logs.Close() })
	defer stop()

	const (
		kb = 1024
		mb = 1024 * kb
	)
	scanner := bufio.NewScanner(logs)
	scanner.Buffer(make([]byte, 0, 64*kb), mb)

	for scanner.Scan() {
		e.Print("%s\n", scanner.Text())
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		slog.Warn("logs: scanner", "err", err)
	}
	return nil
}
