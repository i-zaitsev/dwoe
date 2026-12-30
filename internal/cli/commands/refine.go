package commands

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/pkg/cmd"
)

type cmdRefine struct {
	parentNameOrID string
	name           string
	do             string
	work           string
	detach         bool
}

func (c *cmdRefine) Name() string { return "refine" }
func (c *cmdRefine) Desc() string { return "Refine a completed workspace with a new prompt" }
func (c *cmdRefine) Args() string { return "<parent-name|id> --do <prompt> | --work <path>" }

func (c *cmdRefine) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.do, "do", "", "inline task prompt")
	fs.StringVar(&c.do, "d", "", "inline task prompt")
	fs.StringVar(&c.work, "work", "", "path to work file")
	fs.StringVar(&c.work, "w", "", "path to work file")
	fs.StringVar(&c.name, "name", "", "override workspace name")
	fs.BoolVar(&c.detach, "detach", false, "start and return immediately")
	fs.BoolVar(&c.detach, "D", false, "start and return immediately")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if c.do != "" && c.work != "" {
		return cmd.ScopedError(c, cmd.ArgMutuallyExclusive("--do", "--work"))
	}
	if fs.NArg() == 0 {
		return cmd.ScopedError(c, cmd.ArgMissing("parent workspace"))
	}
	c.parentNameOrID = fs.Arg(0)
	if c.do == "" && c.work == "" {
		return cmd.ScopedError(c, errors.New("either --do or --work is required"))
	}
	return nil
}

func (c *cmdRefine) Run(e *cli.Env) error {
	slog.Info("cli: refine", "parent", c.parentNameOrID, "detach", c.detach)

	prompt := c.do
	if c.work != "" {
		resolved, _, err := resolveWork(c.work)
		if err != nil {
			return cmd.ScopedError(c, err)
		}
		content, err := os.ReadFile(resolved)
		if err != nil {
			return cmd.ScopedError(c, fmt.Errorf("work path: %w", err))
		}
		prompt = string(content)
	}

	runner, err := e.Runner()
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	ctx := e.Context()
	child, err := runner.Refine(ctx, c.parentNameOrID, prompt, c.name)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	parent, err := runner.Get(child.ParentID)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	head, commits, err := workspace.Progress(child.Dir().Work(), child.BaseRev)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if err := runner.Start(ctx, child.ID); err != nil {
		return cmd.ScopedError(c, err)
	}

	e.Print("Refining workspace: %s\n", child.Name)
	e.Print("- ID: %s\n", child.ID)
	e.Print("- Parent: %s\n", c.parentNameOrID)
	e.Print("- Continues from: %s of %s (%s since its start)\n", shortRev(head), parent.Name, commitCount(commits))
	e.Print("- Status: running\n")
	e.Print("- Path: %s\n", child.BasePath)

	if c.detach {
		e.Print("View logs: %s logs %s\n", cli.Prog, child.ID)
		return nil
	}

	if err := runAttached(e, runner, child.ID, child.Name); err != nil {
		return cmd.ScopedError(c, err)
	}
	return nil
}

// commitCount returns n as a number of commits, or "no commits" for zero.
func commitCount(n int) string {
	switch n {
	case 0:
		return "no commits"
	case 1:
		return "1 commit"
	}
	return fmt.Sprintf("%d commits", n)
}
