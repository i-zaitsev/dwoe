// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package web

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/workspace"
	"github.com/i-zaitsev/dwoe/pkg/hio/data"
)

const (
	kb = 1024
	mb = kb * kb
)

// workspaceModel reads workspaces from the view of runs.
type workspaceModel struct {
	view *run.Viewer
}

// resolve finds a workspace by ID first and by name next.
func (m *workspaceModel) resolve(ref string) (*run.Run, error) {
	return lookup(ref, m.view.Get, m.view.GetByName)
}

// lookup tries getID first and falls back to getName only on a not-found error.
func lookup(ref string, getID, getName func(string) (*run.Run, error)) (*run.Run, error) {
	ws, err := getID(ref)
	var missing *run.NotFoundError
	if errors.As(err, &missing) {
		ws, err = getName(ref)
	}
	if err != nil {
		return nil, notFound(err)
	}
	return ws, nil
}

func (m *workspaceModel) index() map[string]batchRef {
	records, err := m.view.BatchRecords()
	if err != nil {
		slog.Debug("web: batch records", "err", err)
		return nil
	}
	return batchIndex(records)
}

// Get reads a workspace as it is recorded. It never changes it.
func (m *workspaceModel) Get(_ context.Context, ref string) (data.Workspace, error) {
	ws, err := m.resolve(ref)
	if err != nil {
		return data.Workspace{}, err
	}

	w := describe(ws)
	b := m.index()[ws.ID]
	w.BatchID, w.BatchColor = b.ID, b.Color

	return w, nil
}

func (m *workspaceModel) List(f data.WorkspaceFilter) ([]data.Workspace, error) {
	list, err := m.view.List()
	if err != nil {
		return nil, err
	}

	batches := m.index()

	var out []data.Workspace
	for _, ws := range list {
		b := batches[ws.ID]
		if !strings.Contains(ws.Name, f.Name) || (f.Batch != "" && b.ID != f.Batch) {
			continue
		}
		w := summarize(ws)
		w.BatchID, w.BatchColor = b.ID, b.Color
		out = append(out, w)
	}

	return out, nil
}

func (m *workspaceModel) Diff(ref string) (data.Diff, error) {
	ws, err := m.resolve(ref)
	if err != nil {
		return data.Diff{}, err
	}

	diff, err := m.view.Diff(ws.ID)
	if err != nil {
		return data.Diff{}, fmt.Errorf("%w: %v", data.ErrUnavailable, err)
	}

	return toDiff(diff), nil
}

func (m *workspaceModel) Logs(ctx context.Context, ref string, follow bool, emit func(data.LogEvent) error) error {
	ws, err := m.resolve(ref)
	if err != nil {
		return err
	}

	rc, err := m.view.Logs(ctx, ws.ID, follow)
	if err != nil {
		return fmt.Errorf("%w: %v", data.ErrUnavailable, err)
	}
	defer func() { _ = rc.Close() }()

	if err = emitEvents(rc, emit); err != nil && ctx.Err() == nil {
		return err
	}

	return nil
}

// emitEvents parses every log line read from r and passes its events to emit.
// It stops at the first error returned by emit.
func emitEvents(r io.Reader, emit func(data.LogEvent) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*kb), mb)
	for sc.Scan() {
		for _, ev := range parseLogEvents(sc.Text()) {
			if err := emit(ev); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// notFound maps the not-found error of a run to the data layer's.
func notFound(err error) error {
	var missing *run.NotFoundError
	if errors.As(err, &missing) {
		return data.ErrRecordNotFound
	}
	return err
}

// summarize converts a workspace to the fields shown in lists.
func summarize(ws *run.Run) data.Workspace {
	w := data.Workspace{
		ID:         ws.ID,
		Name:       ws.Name,
		Status:     ws.Status,
		Exit:       ws.ExitStatus(),
		BasePath:   ws.BasePath,
		WorkDir:    ws.Dir().Work(),
		ParentID:   ws.ParentID,
		CreatedAt:  ws.CreatedAt,
		StartedAt:  ws.StartedAt,
		FinishedAt: ws.FinishedAt,
	}
	if ws.Task != nil {
		w.Description = ws.Task.Description
		if ws.Task.Agent != nil {
			w.Model = ws.Task.Agent.Provider.Model
		}
	}
	return w
}

// describe converts a workspace to all its fields, including the task config and the prompt.
func describe(ws *run.Run) data.Workspace {
	w := summarize(ws)
	if ws.Task == nil {
		return w
	}

	if out, err := yaml.Marshal(ws.Task); err == nil {
		w.TaskConfig = string(out)
	} else {
		w.TaskConfig = "failed to marshal task config"
	}
	w.Prompt = resolvePromptContent(ws)

	return w
}

func toDiff(diff *workspace.DiffInfo) data.Diff {
	commits := make([]data.Commit, 0, len(diff.Commits))
	for _, c := range diff.Commits {
		commits = append(commits, data.Commit{Hash: c.Hash, Message: c.Message})
	}
	return data.Diff{Commits: commits, Stat: diff.Stat, Patch: diff.Diff}
}

// resolvePromptContent returns the task prompt text: the inline prompt, or the
// content of the prompt file that the run keeps in its task folder. Only the
// base name of the stored path is used, so the read stays in that folder.
func resolvePromptContent(ws *run.Run) string {
	if ws.Task.Agent != nil && ws.Task.Agent.TaskPrompt != "" {
		return ws.Task.Agent.TaskPrompt
	}
	name := ws.Task.Source.PromptFile
	if name == "" {
		return ""
	}
	content, err := os.ReadFile(ws.Dir().TaskFile(filepath.Base(name)))
	if err != nil {
		return ""
	}
	return string(content)
}
