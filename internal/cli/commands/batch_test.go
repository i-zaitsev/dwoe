// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/config"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestBatchCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		wantDir string
	}{
		{"dir_only", []string{"./examples"}, "./examples"},
		{"absolute", []string{"/tmp/tasks"}, "/tmp/tasks"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdBatch)
			assert.ErrVal(t, cmd.Parse(tt.args)).Nil().Fatal()
			assert.Eq(t, cmd.dir, tt.wantDir)
		})
	}
}

func TestBatchCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, new(cmdBatch))
}

func TestBatchCmd_Run(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	srcDir := t.TempDir()
	batchDir := t.TempDir()
	writeBatchTaskFile(t, batchDir, "alpha", srcDir)
	writeBatchTaskFile(t, batchDir, "beta", srcDir)

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(taskPath, _ string) (*config.Task, error) {
			return &config.Task{
				Name:   filepath.Base(taskPath),
				Source: config.Source{LocalPath: srcDir},
			}, nil
		},
		ensureRepo: func(_, _, _ string) error { return nil },
	}

	err := cmd.Run(setup.env)
	assert.ErrVal(t, err).Nil().Fatal()

	out := setup.stdout.String()
	assert.ContainsAll(t, out,
		"discovered 2 task(s)",
		"Batch ID:",
		"Summary: 2 total, 2 completed, 0 failed",
	)
}

func TestBatchCmd_Run_PartialFailure(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	srcDir := t.TempDir()
	batchDir := t.TempDir()
	writeBatchTaskFile(t, batchDir, "alpha", srcDir)
	writeBatchTaskFile(t, batchDir, "beta", srcDir)

	var waitCalls int
	setup.docker.WaitContainerFn = func(_ context.Context, _ string) (int, error) {
		waitCalls++
		if waitCalls == 1 {
			return 1, nil
		}
		return 0, nil
	}

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(taskPath, _ string) (*config.Task, error) {
			return &config.Task{
				Name:   filepath.Base(taskPath),
				Source: config.Source{LocalPath: srcDir},
			}, nil
		},
		ensureRepo: func(_, _, _ string) error { return nil },
	}

	err := cmd.Run(setup.env)
	assert.ErrVal(t, err).NotNil().Fatal()

	out := setup.stdout.String()
	assert.ContainsAll(t, out,
		"Summary: 2 total,",
		"1 failed",
	)
}

func TestBatchCmd_Run_DoneTask_KeepsRecordAligned(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	srcDir := t.TempDir()
	doneFile := createDoneWorkspaceTask(t, setup)
	batchDir := filepath.Dir(doneFile)
	testutil.WriteTaskFile(t, filepath.Join(batchDir, "z-beta.yaml"), &config.Task{
		Name:   "beta",
		Source: config.Source{LocalPath: srcDir},
	})

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(taskPath, _ string) (*config.Task, error) {
			return &config.Task{
				Name:   filepath.Base(taskPath),
				Source: config.Source{LocalPath: srcDir},
			}, nil
		},
		ensureRepo: func(_, _, _ string) error { return nil },
	}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()

	recs, err := batch.ReadRecords(setup.env.DataDir(), "")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, recs, 1)
	assert.Len(t, recs[0].Entries, 2)
	assert.Eq(t, recs[0].Entries[0].WorkspaceID, "ws-done")
	assert.NotEq(t, recs[0].Entries[1].WorkspaceID, "ws-done")
	assert.NotZero(t, recs[0].Entries[1].WorkspaceID)
	assert.ContainsAll(t, setup.stdout.String(),
		"Summary: 1 total, 1 completed, 0 failed",
	)
}

func TestDiscoverTasks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"task-a.yaml", "task-b.yaml", "task-c.yaml"} {
		testutil.WriteFile(t, filepath.Join(dir, name), "name: test")
	}

	got, err := discoverTasks(dir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, len(got), 3)

	for i, name := range []string{"task-a.yaml", "task-b.yaml", "task-c.yaml"} {
		assert.Eq(t, filepath.Base(got[i]), name)
	}
}

func TestDiscoverTasks_Recursive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "one", "deep", "task.yaml"), "name: deep")
	testutil.WriteFile(t, filepath.Join(dir, "two", "task.yaml"), "name: two")
	testutil.WriteFile(t, filepath.Join(dir, "task.yaml"), "name: root")

	got, err := discoverTasks(dir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, len(got), 3)
	for _, path := range got {
		assert.Eq(t, filepath.Base(path), "task.yaml")
	}
}

func TestDiscoverTasks_IgnoresNonYAML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "task.yaml"), "name: test")
	testutil.WriteFile(t, filepath.Join(dir, "readme.md"), "# README")
	testutil.WriteFile(t, filepath.Join(dir, "notes.txt"), "notes")

	got, err := discoverTasks(dir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, len(got), 1)
	assert.Eq(t, filepath.Base(got[0]), "task.yaml")
}

func TestDiscoverTasks_Empty(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, err := discoverTasks(dir)
	assert.ErrVal(t, err).NotNil().Fatal()
}

func TestBatchCmd_Run_WithSourceDir(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	srcDir := t.TempDir()
	setup.env.SetSourceDir(srcDir)

	batchDir := t.TempDir()
	promptFile := filepath.Join(batchDir, "prompt.md")
	testutil.WriteFile(t, promptFile, "do the thing")
	testutil.WriteTaskFile(t, filepath.Join(batchDir, "task-light.yaml"), &config.Task{
		Name:   "light-task",
		Source: config.Source{PromptFile: promptFile},
	})

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(_, _ string) (*config.Task, error) {
			return &config.Task{
				Name:   "light-task",
				Source: config.Source{},
			}, nil
		},
		ensureRepo: func(_, _, _ string) error { return nil },
	}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(),
		"discovered 1 task(s)",
		"Batch ID:",
		"Summary: 1 total, 1 completed, 0 failed",
	)
}
