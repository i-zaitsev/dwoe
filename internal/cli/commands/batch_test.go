// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/task"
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
	checkParseFails(t, func() cli.Command { return new(cmdBatch) })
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
		loadConfig: func(taskPath, _ string) (*task.Config, error) {
			return &task.Config{
				Name:   filepath.Base(taskPath),
				Source: task.Source{LocalPath: srcDir},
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

	var started atomic.Int32
	setup.script = func(context.Context, sandbox.Spec, io.Writer) int {
		if started.Add(1) == 1 {
			return 1
		}
		return 0
	}

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(taskPath, _ string) (*task.Config, error) {
			return &task.Config{
				Name:   filepath.Base(taskPath),
				Source: task.Source{LocalPath: srcDir},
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

type failingStart struct {
	sandbox.Runtime
	prefix string
}

func (r failingStart) Start(ctx context.Context, spec sandbox.Spec) error {
	if strings.HasPrefix(spec.Name, r.prefix) {
		return errors.New("no address pool left")
	}
	return r.Runtime.Start(ctx, spec)
}

func TestBatchCmd_Run_oneStartFails_runsTheRestAndSavesTheRecord(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.env.SetNewRunner(func() (*run.Runner, error) {
		return run.NewRunner(setup.dataDir, setup.store, failingStart{Runtime: setup.rt, prefix: "alpha"}), nil
	})
	srcDir := t.TempDir()
	batchDir := t.TempDir()
	writeBatchTaskFile(t, batchDir, "alpha", srcDir)
	writeBatchTaskFile(t, batchDir, "beta", srcDir)

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(string, string) (*task.Config, error) {
			return &task.Config{Source: task.Source{LocalPath: srcDir}}, nil
		},
		ensureRepo: func(_, _, _ string) error { return nil },
	}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Contains("1 of 2 task(s) did not start").Fatal()
	assert.Contains(t, setup.stderr.String(), "no address pool left")
	assert.ContainsAll(t, setup.stdout.String(), "Batch ID:", "Summary: 1 total, 1 completed, 0 failed")
	records, errRead := batch.ReadRecords(setup.dataDir, "")
	assert.ErrVal(t, errRead).Nil().Fatal()
	assert.Len(t, records, 1)
	assert.Len(t, records[0].Entries, 2)
	statuses := make(map[string]string)
	for _, entry := range records[0].Entries {
		rec := setup.stored(t, entry.WorkspaceID)
		statuses[rec.Name] = rec.Status
	}
	assert.Eq(t, statuses["alpha"], run.StatusPending)
	assert.Eq(t, statuses["beta"], run.StatusCompleted)
}

func TestBatchCmd_Run_interrupted_stopsRuns(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	srcDir := t.TempDir()
	batchDir := t.TempDir()
	testutil.WriteBatchTaskFile(t, batchDir, &task.Config{
		Name:   "alpha",
		Source: task.Source{LocalPath: srcDir},
		Agent:  &task.Agent{EnvVars: map[string]string{blockEnv: "1"}},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	setup.env.SetContext(ctx)

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(string, string) (*task.Config, error) {
			return &task.Config{Source: task.Source{LocalPath: srcDir}}, nil
		},
		ensureRepo: func(_, _, _ string) error { return nil },
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Run(setup.env) }()

	var id, box string
	for deadline := time.Now().Add(5 * time.Second); id == "" && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		records, err := setup.store.List()
		assert.ErrVal(t, err).Nil().Fatal()
		for _, rec := range records {
			if rec.Status == run.StatusRunning {
				id, box = rec.ID, rec.Sandbox
			}
		}
	}
	assert.NotZero(t, id)
	cancel()

	select {
	case err := <-done:
		assert.ErrVal(t, err).NotNil().Fatal()
	case <-time.After(5 * time.Second):
		t.Fatal("batch did not return after the interrupt")
	}
	rec := setup.stored(t, id)
	assert.Eq(t, rec.Status, run.StatusStopped)
	assert.Eq(t, rec.Sandbox, "")
	_, err := setup.rt.Status(context.Background(), box)
	assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
}

func TestBatchCmd_Run_DoneTask_KeepsRecordAligned(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	srcDir := t.TempDir()
	doneFile := createDoneWorkspaceTask(t, setup)
	batchDir := filepath.Dir(doneFile)
	testutil.WriteTaskFile(t, filepath.Join(batchDir, "z-beta.yaml"), &task.Config{
		Name:   "beta",
		Source: task.Source{LocalPath: srcDir},
	})

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(taskPath, _ string) (*task.Config, error) {
			return &task.Config{
				Name:   filepath.Base(taskPath),
				Source: task.Source{LocalPath: srcDir},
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
	testutil.WriteTaskFile(t, filepath.Join(batchDir, "task-light.yaml"), &task.Config{
		Name:   "light-task",
		Source: task.Source{PromptFile: promptFile},
	})

	cmd := &cmdBatch{
		dir: batchDir,
		loadConfig: func(_, _ string) (*task.Config, error) {
			return &task.Config{
				Name:   "light-task",
				Source: task.Source{},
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
