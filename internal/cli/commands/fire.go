// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/namegen"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/pkg/cmd"
)

// cmdFire
type cmdFire struct {
	repo     string // repository URL or local path
	work     string // path to a file or directory with instructions (like task.yaml but any format)
	do       string // inline task prompt (alternative to --work)
	model    string // quick config: model to use
	provider string // agent provider (anthropic, openai, noop)
	batchID  string // optional batch group ID
}

func newCmdFire() *cmdFire {
	return &cmdFire{}
}

func (c *cmdFire) Name() string { return "fire" }
func (c *cmdFire) Desc() string { return "Quick-start a workspace from a repo, or empty without one" }
func (c *cmdFire) Args() string { return "[--repo <url|path>] --do <prompt> | --work <path> [flags]" }

func (c *cmdFire) Parse(args []string) error {
	fs := cmd.NewFlagSet(c)
	fs.StringVar(&c.repo, "repo", "", "repository URL or local path")
	fs.StringVar(&c.repo, "r", "", "repository URL or local path")
	fs.StringVar(&c.work, "work", "", "path to a file or directory with instructions")
	fs.StringVar(&c.work, "w", "", "path to a file or directory with instructions")
	fs.StringVar(&c.do, "do", "", "inline task prompt")
	fs.StringVar(&c.model, "model", "", "model to use")
	fs.StringVar(&c.model, "m", "", "model to use")
	fs.StringVar(&c.provider, "provider", "", "agent provider (anthropic, openai, noop)")
	fs.StringVar(&c.batchID, "batch", "", "batch group ID")
	fs.StringVar(&c.batchID, "b", "", "batch group ID")
	err := fs.Parse(args)
	if err != nil {
		return cmd.ScopedError(c, err)
	}
	if c.repo == "" && c.do == "" && c.work == "" {
		return cmd.ScopedError(c, errors.New("without --repo give --do or --work"))
	}
	if c.do != "" && c.work != "" {
		return cmd.ScopedError(c, cmd.ArgMutuallyExclusive("--do", "--work"))
	}
	if c.batchID != "" {
		if errID := namegen.Validate("batch ID", c.batchID); errID != nil {
			return cmd.ScopedError(c, errID)
		}
	}
	return nil
}

func (c *cmdFire) Run(e *cli.Env) error {
	slog.Info("cli: fire", "repo", c.repo, "work", c.work, "model", c.model)

	ctx := e.Context()
	global, err := task.LoadGlobal(e.DataDir())
	if err != nil {
		return cmd.ScopedError(c, fmt.Errorf("load global config: %w", err))
	}

	if c.provider == "" {
		c.provider = e.Provider()
	}
	providerName, err := provider.ParseName(c.provider)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	seed := &task.Config{
		Agent: &task.Agent{
			Provider: provider.Provider{Name: providerName, Model: c.model},
		},
	}

	if c.do != "" {
		seed.Agent.TaskPrompt = c.do
	} else if c.work != "" {
		promptFile, temp, err := resolveWork(c.work)
		if err != nil {
			return cmd.ScopedError(c, err)
		}
		if temp {
			defer removeTmpFile(promptFile)
		}
		seed.Source.PromptFile = promptFile
	}
	switch {
	case c.repo == "":
		seed.Source.Empty = true
	case isRepoURL(c.repo):
		seed.Source.Repo = c.repo
		seed.Source.Branch = "main"
	default:
		abs, errAbs := filepath.Abs(c.repo)
		if errAbs != nil {
			return cmd.ScopedError(c, fmt.Errorf("resolve repo path: %w", errAbs))
		}
		seed.Source.LocalPath = abs
	}

	if name, email := gitIdentity(); name != "" || email != "" {
		seed.Git = &task.GitUser{Name: name, Email: email}
	}

	if e.NoProxy() {
		seed.NoProxy = true
	}
	if e.TaskName() != "" {
		seed.Name = e.TaskName()
	}
	cfg := task.NewFrom(seed, global)

	runner, err := e.Runner()
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	ws, err := runner.Create(cfg)
	if err != nil {
		return cmd.ScopedError(c, err)
	}

	if err := runner.Start(ctx, ws.ID); err != nil {
		return cmd.ScopedError(c, err)
	}

	e.Print("Started workspace: %s\n", ws.Name)
	e.Print("- ID: %s\n", ws.ID)
	printStartsFrom(e, ws)

	if c.batchID != "" {
		source := c.repo
		if cfg.Source.LocalPath != "" {
			source = cfg.Source.LocalPath
		}
		entry := batch.Entry{WorkspaceID: ws.ID}
		if errBatch := batch.AddEntry(e.DataDir(), c.batchID, source, e.Now(), entry); errBatch != nil {
			return cmd.ScopedError(c, errBatch)
		}
		e.Print("- Batch: %s\n", c.batchID)
	}

	e.Print("View logs: %s logs %s\n", cli.Prog, ws.ID)

	return nil
}

func gitIdentity() (string, string) {
	name, _ := exec.Command("git", "config", "--global", "user.name").Output()
	email, _ := exec.Command("git", "config", "--global", "user.email").Output()
	return strings.TrimSpace(string(name)), strings.TrimSpace(string(email))
}

func isRepoURL(s string) bool {
	return strings.Contains(s, "://") || strings.HasPrefix(s, "git@")
}

func resolveWork(path string) (string, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false, fmt.Errorf("work path: %w", err)
	}
	if !info.IsDir() {
		abs, errAbs := filepath.Abs(path)
		return abs, false, errAbs
	}

	content, errCat := catFiles(path)
	if errCat != nil {
		return "", false, errCat
	}

	tmpName, errTmp := writeTmpFile(content)
	if errTmp != nil {
		return "", false, errTmp
	}

	return tmpName, true, nil
}

func removeTmpFile(path string) {
	if err := os.Remove(path); err != nil {
		slog.Warn("cli: fire: remove temp file", "path", path, "err", err)
	}
}

func catFiles(path string) (string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return "", fmt.Errorf("read work dir: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var buf strings.Builder
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, errRead := os.ReadFile(filepath.Join(path, e.Name()))
		if errRead != nil {
			return "", fmt.Errorf("read %s: %w", e.Name(), errRead)
		}
		_, _ = fmt.Fprintf(&buf, "# %s\n\n%s\n\n---\n\n", e.Name(), string(data))
	}

	return buf.String(), nil
}

func writeTmpFile(content string) (string, error) {
	tmp, errTmp := os.CreateTemp("", "TASK-*.md")
	if errTmp != nil {
		return "", fmt.Errorf("create temp: %w", errTmp)
	}
	defer tmp.Close()
	if _, errW := tmp.WriteString(content); errW != nil {
		return "", fmt.Errorf("write temp: %w", errW)
	}
	return tmp.Name(), nil
}

// printStartsFrom prints the commit that the workspace of a new run starts
// from, and its source.
func printStartsFrom(e *cli.Env, ws *run.Run) {
	source := ws.Task.Source.LocalPath
	if source == "" {
		source = ws.Task.Source.Repo
	}
	if source == "" {
		e.Print("- Starts from: %s\n", shortRev(ws.BaseRev))
		return
	}
	e.Print("- Starts from: %s of %s\n", shortRev(ws.BaseRev), source)
}

// shortRev returns the first seven characters of the revision rev.
func shortRev(rev string) string {
	return rev[:min(7, len(rev))]
}
