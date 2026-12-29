// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"text/tabwriter"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdList displays all known workspaces.
//
// The format flag controls the output format.
// Supported formats are "table" (default) and "json".
type cmdList struct {
	format string
}

// Name returns the subcommand name.
func (c *cmdList) Name() string { return "list" }
func (c *cmdList) Desc() string { return "List workspaces" }
func (c *cmdList) Args() string { return "[--format FMT]" }

// Parse expects the arguments for the subcommand.
// The optional format flag selects the output format: "table" or "json".
func (c *cmdList) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.format, "format", "table", "output format (table, json)")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if c.format != "table" && c.format != "json" {
		return cmd.ScopedError(c, cmd.ArgInvalid("--format "+c.format))
	}
	return nil
}

// Run lists all workspaces in the configured data directory.
func (c *cmdList) Run(e *cli.Env) error {
	slog.Info("cli: list", "format", c.format)

	workspaces, err := e.Viewer().List()
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if c.format == "table" {
		return printTable(e, workspaces)
	}

	return printJSON(e, workspaces)
}

// printTable writes workspaces as a tab-aligned table to stdout.
func printTable(e *cli.Env, wss []*run.Run) error {
	if len(wss) == 0 {
		e.Print("No workspaces found.\n")
		return nil
	}
	tw := tabwriter.NewWriter(e.Stdout(), 0, 4, 2, ' ', tabwriter.TabIndent)
	_, _ = fmt.Fprintln(tw, "NAME\tID\tSTATUS\tRUNTIME\tEXIT\tCREATED\tSTARTED\tFINISHED")
	for _, ws := range wss {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			ws.Name,
			cli.CutIfLong(ws.ID),
			ws.Status,
			nameOrDash(ws.RuntimeName()),
			ws.ExitStatus(),
			cli.FmtTime(ws.CreatedAt),
			cli.FmtTime(ws.StartedAt),
			cli.FmtTime(ws.FinishedAt),
		)
	}
	return tw.Flush()
}

// printJSON writes workspaces as indented JSON to stdout.
func printJSON(e *cli.Env, wss []*run.Run) error {
	enc := json.NewEncoder(e.Stdout())
	enc.SetIndent("", "  ")
	return enc.Encode(wss)
}

func nameOrDash(name string) string {
	if name != "" {
		return name
	}
	return "-"
}
