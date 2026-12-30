// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run_test

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/namegen"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/state"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

var errBoom = errors.New("boom")

func TestRunner_Create(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	src := testutil.GitRepo(t, map[string]string{"main.go": "package main"})
	testutil.WriteFile(t, filepath.Join(src, "main.go"), "package main // dirty")
	testutil.WriteFile(t, filepath.Join(src, "untracked.txt"), "untracked")

	r, err := f.runner.Create(testTask(&task.Config{
		Name:   "test-task",
		Source: task.Source{LocalPath: src},
	}))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NotZero(t, r.ID)
	assert.Eq(t, r.Name, "test-task")
	assert.Eq(t, r.Status, run.StatusPending)
	assert.NotNil(t, r.CreatedAt)
	assert.Eq(t, f.stored(t, r.ID).Name, "test-task")
	for _, dir := range []string{"workspace", "logs/agent", "logs/proxy", ".docker", "config.yaml"} {
		assert.PathExists(t, filepath.Join(r.BasePath, dir))
	}
	assert.Eq(t, r.BaseRev, mustGit(t, "-C", src, "rev-parse", "HEAD"))
	assert.Eq(t, r.BaseRev, mustGit(t, "-C", r.Dir().Work(), "rev-parse", "HEAD"))
	assert.Eq(t, f.stored(t, r.ID).BaseRev, r.BaseRev)
	assert.Eq(t, mustGit(t, "-C", r.Dir().Work(), "ls-files"), "main.go")
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(r.Dir().Work(), "main.go")), "package main")
	assert.Eq(t, mustGit(t, "-C", r.Dir().Work(), "status", "--porcelain", "--ignored"), "")
	assert.Eq(t, mustGit(t, "-C", r.Dir().Work(), "log", "--oneline"), mustGit(t, "-C", src, "log", "--oneline"))
}

func TestRunner_Create_emptySource_startsWithOneEmptyCommit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	r, err := f.runner.Create(testTask(&task.Config{
		Name:   "greenfield",
		Source: task.Source{Empty: true},
	}))

	assert.ErrVal(t, err).Nil().Fatal()
	work := r.Dir().Work()
	assert.Eq(t, r.BaseRev, mustGit(t, "-C", work, "rev-parse", "HEAD"))
	assert.Eq(t, mustGit(t, "-C", work, "rev-list", "--count", "HEAD"), "1")
	assert.Eq(t, mustGit(t, "-C", work, "ls-tree", "-r", "HEAD"), "")
	assert.Eq(t, mustGit(t, "-C", work, "status", "--porcelain", "--ignored"), "")
	entries, err := os.ReadDir(work)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, entries, 1)
	assert.Eq(t, entries[0].Name(), ".git")
}

func TestRunner_Create_sourceRefused_leavesNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		source  func(t *testing.T) string
		wantErr string
	}{
		{"plain_folder", func(t *testing.T) string { return t.TempDir() }, "is not a git repository"},
		{"subfolder", func(t *testing.T) string {
			return filepath.Join(testutil.GitRepo(t, map[string]string{"sub/a.txt": "a"}), "sub")
		}, "is not a git repository"},
		{"no_commit", func(t *testing.T) string {
			dir := t.TempDir()
			mustGit(t, "-C", dir, "init", "--quiet")
			return dir
		}, "has no commit yet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)

			_, err := f.runner.Create(testTask(&task.Config{Name: "job", Source: task.Source{LocalPath: tt.source(t)}}))

			assert.ErrVal(t, err).Contains(tt.wantErr).Fatal()
			assert.Eq(t, testutil.DirCount(f.dataDir, "workspaces", "*"), 0)
			list, err := f.store.List()
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Len(t, list, 0)
		})
	}
}

func TestRunner_injectedSources_setTimeIDAndName(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	dataDir := t.TempDir()
	store := state.NewStore(dataDir)
	rt := sandbox.NewTestRuntime(func(context.Context, sandbox.Spec, io.Writer) int { return 0 })
	runner := run.NewRunner(dataDir, store, rt,
		run.WithClock(func() time.Time { return at }),
		run.WithIDs(func() string { return "id-1" }),
		run.WithNames(func() string { return "fixed-name" }),
	)

	r, err := runner.Create(testTask(&task.Config{Source: task.Source{LocalPath: testutil.GitRepo(t, nil)}}))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, runner.Start(context.Background(), r.ID)).Nil().Fatal()
	_, err = runner.Wait(context.Background(), r.ID)
	assert.ErrVal(t, err).Nil().Fatal()

	rec, err := store.Load("id-1")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, rec.Name, "fixed-name")
	assert.True(t, rec.CreatedAt.Equal(at))
	assert.True(t, rec.StartedAt.Equal(at))
	assert.True(t, rec.FinishedAt.Equal(at))
}

func TestRunner_Create_duplicateName_getsSuffix(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	src := testutil.GitRepo(t, nil)
	cfg := func() *task.Config {
		return testTask(&task.Config{Name: "dup-test", Source: task.Source{LocalPath: src}})
	}

	first, err := f.runner.Create(cfg())
	assert.ErrVal(t, err).Nil().Fatal()
	second, err := f.runner.Create(cfg())
	assert.ErrVal(t, err).Nil().Fatal()

	assert.Eq(t, first.Name, "dup-test")
	assert.Eq(t, second.Name, "dup-test-1")
}

func TestRunner_Create_storesTaskFilesOutsideWorkspace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		inRepo bool
		source func(path string) task.Source
		stored func(src task.Source) string
	}{
		{
			name:   "prompt_outside_repo",
			source: func(path string) task.Source { return task.Source{PromptFile: path} },
			stored: func(src task.Source) string { return src.PromptFile },
		},
		{
			name:   "prompt_inside_repo",
			inRepo: true,
			source: func(path string) task.Source { return task.Source{PromptFile: path} },
			stored: func(src task.Source) string { return src.PromptFile },
		},
		{
			name:   "spec_outside_repo",
			source: func(path string) task.Source { return task.Source{SpecFile: path} },
			stored: func(src task.Source) string { return src.SpecFile },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			srcDir := testutil.GitRepo(t, map[string]string{"CLAUDE.md": "project rules"})
			fileDir := t.TempDir()
			if tt.inRepo {
				fileDir = srcDir
			}
			filePath := filepath.Join(fileDir, "task.md")
			testutil.WriteFile(t, filePath, "Do the thing")
			source := tt.source(filePath)
			source.LocalPath = srcDir

			r, err := f.runner.Create(testTask(&task.Config{Name: "files", Source: source}))

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, testutil.ReadFile(t, r.Dir().TaskFile("task.md")), "Do the thing")
			assert.Eq(t, tt.stored(r.Task.Source), "task.md")
			assert.NoPathExists(t, filepath.Join(r.Dir().Work(), "task.md"))
			assert.Eq(t, testutil.ReadFile(t, filepath.Join(r.Dir().Work(), "CLAUDE.md")), "project rules")
			assert.Eq(t, mustGit(t, "-C", r.Dir().Work(), "ls-files"), "CLAUDE.md")
			assert.Eq(t, mustGit(t, "-C", r.Dir().Work(), "status", "--porcelain", "--ignored"), "")
			cfg := testutil.ReadFile(t, filepath.Join(r.BasePath, "config.yaml"))
			assert.Contains(t, cfg, "_file: task.md")
			assert.False(t, strings.Contains(cfg, filePath))
		})
	}
}

func TestRunner_Create_sandboxGetsTaskFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	prompt := filepath.Join(t.TempDir(), "prompt.md")
	testutil.WriteFile(t, prompt, "Do the thing")

	r, err := f.runner.Create(testTask(&task.Config{
		Name:   "files",
		Source: task.Source{LocalPath: testutil.GitRepo(t, nil), PromptFile: prompt},
	}))
	assert.ErrVal(t, err).Nil().Fatal()

	spec, err := r.SandboxSpec(func(string) string { return "" })

	assert.ErrVal(t, err).Nil().Fatal()
	files := make(map[string]string)
	for _, file := range spec.Files {
		files[file.Path] = string(file.Content)
	}
	assert.Eq(t, files["/task/prompt.md"], "Do the thing")
	assert.Contains(t, files["/home/agent/.claude/CLAUDE.md"], "Commit")
	assert.Eq(t, spec.Env["TASK_PROMPT"], "Follow the instructions in /task/prompt.md")
}

func TestRunner_Create_invalidTask_leavesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	_, err := f.runner.Create(testTask(&task.Config{Name: "no-source"}))

	assert.ErrVal(t, err).NotNil().Fatal()
	assert.Eq(t, testutil.DirCount(f.dataDir, "workspaces", "*"), 0)
	list, err := f.store.List()
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, list, 0)
}

func TestRunner_Create_missingPromptFile_leavesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	_, err := f.runner.Create(testTask(&task.Config{
		Name:   "bad-prompt",
		Source: task.Source{LocalPath: testutil.GitRepo(t, nil), PromptFile: "/no/such/file.md"},
	}))

	assert.ErrVal(t, err).NotNil().Fatal()
	assert.Eq(t, testutil.DirCount(f.dataDir, "workspaces", "*"), 0)
}

func TestRunner_Start(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()

	r := f.started(t, "job")

	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Status, run.StatusRunning)
	assert.Eq(t, rec.Sandbox, "job-"+r.ID[:8])
	assert.Eq(t, rec.Runtime, "test")
	assert.NotNil(t, rec.StartedAt)
	st, err := f.boxStatus(t, rec.Sandbox)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, st.Running)

	assert.ErrVal(t, f.runner.Start(ctx, r.ID)).Contains("invalid status").Fatal()
	assert.ErrVal(t, f.runner.Start(ctx, "nope")).As(new(*run.NotFoundError)).Fatal()
}

func TestRunner_Start_sandboxFails_staysPending(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.rt.startErr = errBoom
	r, err := f.runner.Create(testTask(&task.Config{
		Name:   "job",
		Source: task.Source{LocalPath: testutil.GitRepo(t, nil)},
	}))
	assert.ErrVal(t, err).Nil().Fatal()

	err = f.runner.Start(context.Background(), r.ID)

	assert.ErrVal(t, err).Is(errBoom).Fatal()
	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Status, run.StatusPending)
	assert.Eq(t, rec.Sandbox, "")
}

func TestRunner_Start_again_clearsOldExit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "0efff993-f2b2", run.StatusStopped)
	writeExit(t, rec, 1)

	assert.ErrVal(t, f.runner.Start(context.Background(), rec.ID)).Nil().Fatal()
	t.Cleanup(func() { _ = f.runner.Cleanup(context.Background(), rec.ID) })

	got, err := f.viewer.Get(rec.ID)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, got.Status, run.StatusRunning)
}

func TestRunner_Wait(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		code       int
		wantStatus string
		wantDone   bool
	}{
		{"success", 0, run.StatusCompleted, true},
		{"failure", 1, run.StatusFailed, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			r := f.started(t, "job")
			f.exit(t, r, tt.code)

			code, err := f.runner.Wait(context.Background(), r.ID)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, code, tt.code)
			rec := f.stored(t, r.ID)
			assert.Eq(t, rec.Status, tt.wantStatus)
			assert.NotNil(t, rec.FinishedAt)
			assert.NotNil(t, rec.ExitCode)
			assert.Eq(t, *rec.ExitCode, tt.code)
			assert.Eq(t, r.Dir().Done(r.Task), tt.wantDone)
		})
	}
}

func TestRunner_Wait_afterSettle_returnsStoredCode(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	r := f.started(t, "job")
	f.exit(t, r, 3)
	assert.ErrVal(t, f.runner.Settle(ctx, r.ID)).Nil().Fatal()

	code, err := f.runner.Wait(ctx, r.ID)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, code, 3)
}

func TestRunner_Wait_sandboxGone_usesTheExitFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "ws-1", run.StatusRunning)
	rec.Sandbox = "gone-box"
	assert.ErrVal(t, f.store.Save(rec)).Nil().Fatal()
	writeExit(t, rec, 0)

	code, err := f.runner.Wait(context.Background(), "ws-1")

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, code, 0)
	assert.Eq(t, f.stored(t, "ws-1").Status, run.StatusCompleted)
}

func TestRunner_Wait_neverStarted_fails(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "ws-1", run.StatusPending)

	_, err := f.runner.Wait(context.Background(), "ws-1")

	assert.ErrVal(t, err).NotNil().Fatal()
}

func TestRunner_Stop(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := f.started(t, "job")

	err := f.runner.Stop(context.Background(), r.ID, time.Second)

	assert.ErrVal(t, err).Nil().Fatal()
	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Status, run.StatusStopped)
	assert.Eq(t, rec.ExitStatus(), "stopped by user")
	st, err := f.boxStatus(t, rec.Sandbox)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.False(t, st.Running)
}

func TestRunner_Stop_notRunning_isNoop(t *testing.T) {
	t.Parallel()

	for _, status := range []string{run.StatusPending, run.StatusStopped, run.StatusCompleted, run.StatusFailed} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.seed(t, "ws-1", status)

			err := f.runner.Stop(context.Background(), "ws-1", time.Second)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, f.stored(t, "ws-1").Status, status)
		})
	}
}

func TestRunner_Stop_sandboxGone_marksStopped(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "ws-1", run.StatusRunning)

	err := f.runner.Stop(context.Background(), "ws-1", time.Second)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, f.stored(t, "ws-1").Status, run.StatusStopped)
}

func TestRunner_Stop_settledMeanwhile_staysStopped(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	r := f.started(t, "job")
	f.rt.afterStop = func() {
		assert.ErrVal(t, f.runner.Settle(ctx, r.ID)).Nil().Fatal()
	}

	err := f.runner.Stop(ctx, r.ID, time.Second)

	assert.ErrVal(t, err).Nil().Fatal()
	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Status, run.StatusStopped)
	assert.Eq(t, rec.ExitStatus(), "stopped by user")
}

func TestRunner_Stop_sandboxFails_canBeRepeated(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	r := f.started(t, "job")
	box := f.stored(t, r.ID).Sandbox
	f.rt.stopErr = errBoom

	err := f.runner.Stop(ctx, r.ID, time.Second)

	assert.ErrVal(t, err).Is(errBoom).Fatal()
	st, errStatus := f.boxStatus(t, box)
	assert.ErrVal(t, errStatus).Nil().Fatal()
	assert.True(t, st.Running)

	f.rt.stopErr = nil
	err = f.runner.Stop(ctx, r.ID, time.Second)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, f.stored(t, r.ID).Status, run.StatusStopped)
	st, errStatus = f.boxStatus(t, box)
	assert.ErrVal(t, errStatus).Nil().Fatal()
	assert.False(t, st.Running)
}

func TestRunner_Cleanup_runningRun_keepsSandbox(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := f.started(t, "job")
	box := f.stored(t, r.ID).Sandbox

	err := f.runner.Cleanup(context.Background(), r.ID)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, f.stored(t, r.ID).Sandbox, box)
	st, err := f.boxStatus(t, box)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, st.Running)
}

func TestRunner_Cleanup(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	r := f.started(t, "job")
	box := f.stored(t, r.ID).Sandbox
	f.exit(t, r, 0)
	_, err := f.runner.Wait(ctx, r.ID)
	assert.ErrVal(t, err).Nil().Fatal()

	err = f.runner.Cleanup(ctx, r.ID)

	assert.ErrVal(t, err).Nil().Fatal()
	_, err = f.boxStatus(t, box)
	assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Sandbox, "")
	assert.Eq(t, rec.Runtime, "test")
	assert.Eq(t, rec.Status, run.StatusCompleted)
	assert.PathExists(t, r.BasePath)
}

func TestRunner_Start_otherRuntime_storesNewName(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	r := f.started(t, "job")
	assert.ErrVal(t, f.runner.Stop(ctx, r.ID, time.Second)).Nil().Fatal()
	assert.ErrVal(t, f.runner.Cleanup(ctx, r.ID)).Nil().Fatal()
	assert.Eq(t, f.stored(t, r.ID).Runtime, "test")

	f.rt.name = "host"
	assert.ErrVal(t, f.runner.Start(ctx, r.ID)).Nil().Fatal()
	t.Cleanup(func() { _ = f.rt.Runtime.Remove(ctx, f.stored(t, r.ID).Sandbox) })

	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Status, run.StatusRunning)
	assert.Eq(t, rec.Runtime, "host")
}

func TestRunner_oldRecord_withoutRuntime(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		status string
		opts   []seedOpt
		want   string
	}{
		{"started", run.StatusCompleted, []seedOpt{func(rec *run.Record) { rec.StartedAt = &at }}, "docker"},
		{"never_started", run.StatusPending, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			rec := f.seed(t, "0efff993-f2b2", tt.status, tt.opts...)
			assert.ContainsNone(t, stateFile(t, f), `"runtime"`)

			got, err := f.viewer.Get(rec.ID)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, got.Runtime, "")
			assert.Eq(t, got.RuntimeName(), tt.want)
		})
	}
}

func TestRunner_Destroy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		keepDir bool
	}{
		{"keep_dir", true},
		{"remove_dir", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			r := f.started(t, "job")
			box := f.stored(t, r.ID).Sandbox

			err := f.runner.Destroy(context.Background(), r.ID, run.DestroyOpts{KeepDir: tt.keepDir})

			assert.ErrVal(t, err).Nil().Fatal()
			_, err = f.store.Load(r.ID)
			assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
			_, err = f.boxStatus(t, box)
			assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
			assert.Eq(t, testutil.FileExists(r.BasePath), tt.keepDir)
		})
	}
}

func TestRunner_Destroy_removeFails_keepsEverything(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	r := f.started(t, "job")
	f.rt.removeErr = errBoom

	err := f.runner.Destroy(context.Background(), r.ID, run.DestroyOpts{})

	assert.ErrVal(t, err).Is(errBoom).Fatal()
	assert.Eq(t, f.stored(t, r.ID).Status, run.StatusRunning)
	assert.PathExists(t, r.BasePath)
}

func TestRunner_Settle_finished(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		code       int
		dropExit   bool
		wantStatus string
		wantDone   bool
	}{
		{"exit_file_success", 0, false, run.StatusCompleted, true},
		{"exit_file_failure", 2, false, run.StatusFailed, false},
		{"sandbox_status_only", 0, true, run.StatusCompleted, true},
		{"sandbox_status_only_failure", 4, true, run.StatusFailed, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			r := f.started(t, "job")
			box := f.stored(t, r.ID).Sandbox
			f.exit(t, r, tt.code)
			if tt.dropExit {
				assert.ErrVal(t, os.Remove(filepath.Join(r.Dir().Logs(), sandbox.ExitFile))).Nil().Fatal()
			}

			err := f.runner.Settle(context.Background(), r.ID)

			assert.ErrVal(t, err).Nil().Fatal()
			rec := f.stored(t, r.ID)
			assert.Eq(t, rec.Status, tt.wantStatus)
			assert.NotNil(t, rec.ExitCode)
			assert.Eq(t, *rec.ExitCode, tt.code)
			assert.Eq(t, rec.Sandbox, "")
			_, err = f.boxStatus(t, box)
			assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
			assert.Eq(t, r.Dir().Done(r.Task), tt.wantDone)
		})
	}
}

func TestRunner_Settle_restartedMeanwhile_leavesNewExecution(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	r := f.started(t, "job")
	box := f.stored(t, r.ID).Sandbox
	f.exit(t, r, 3)
	assert.ErrVal(t, os.Remove(filepath.Join(r.Dir().Logs(), sandbox.ExitFile))).Nil().Fatal()
	f.rt.afterStatus = func() {
		assert.ErrVal(t, f.runner.Stop(ctx, r.ID, time.Second)).Nil().Fatal()
		assert.ErrVal(t, f.runner.Start(ctx, r.ID)).Nil().Fatal()
	}

	err := f.runner.Settle(ctx, r.ID)

	assert.ErrVal(t, err).Nil().Fatal()
	rec := f.stored(t, r.ID)
	assert.Eq(t, rec.Status, run.StatusRunning)
	assert.Nil(t, rec.ExitCode)
	assert.Eq(t, rec.Sandbox, box)
	st, err := f.boxStatus(t, box)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, st.Running)
}

func TestRunner_Settle_lost_marksFailed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "ws-1", run.StatusRunning)

	err := f.runner.Settle(context.Background(), "ws-1")

	assert.ErrVal(t, err).Nil().Fatal()
	rec := f.stored(t, "ws-1")
	assert.Eq(t, rec.Status, run.StatusFailed)
	assert.Eq(t, rec.ExitStatus(), "sandbox lost")
	assert.NotNil(t, rec.FinishedAt)
}

func TestRunner_Settle_leavesAlone(t *testing.T) {
	t.Parallel()

	t.Run("still_running", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		r := f.started(t, "job")

		err := f.runner.Settle(context.Background(), r.ID)

		assert.ErrVal(t, err).Nil().Fatal()
		rec := f.stored(t, r.ID)
		assert.Eq(t, rec.Status, run.StatusRunning)
		st, err := f.boxStatus(t, rec.Sandbox)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.True(t, st.Running)
	})

	t.Run("sandbox_unreachable", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		r := f.started(t, "job")
		f.rt.statusErr = errBoom

		err := f.runner.Settle(context.Background(), r.ID)

		assert.ErrVal(t, err).Is(errBoom).Fatal()
		rec := f.stored(t, r.ID)
		assert.Eq(t, rec.Status, run.StatusRunning)
		st, err := f.boxStatus(t, rec.Sandbox)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.True(t, st.Running)
	})

	t.Run("already_closed", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		rec := f.seed(t, "ws-1", run.StatusStopped)
		writeExit(t, rec, 0)

		err := f.runner.Settle(context.Background(), "ws-1")

		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, f.stored(t, "ws-1").Status, run.StatusStopped)
	})
}

func TestRunner_SettleAll(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	finished := f.started(t, "finished")
	f.exit(t, finished, 0)
	live := f.started(t, "live")
	f.seed(t, "lost", run.StatusRunning)
	f.seed(t, "idle", run.StatusPending)

	settled, err := f.runner.SettleAll(context.Background())

	assert.ErrVal(t, err).Nil().Fatal()
	names := make([]string, len(settled))
	for i, rec := range settled {
		names[i] = rec.Name + "=" + rec.Status
	}
	assert.NoDiff(t, []string{"finished=completed", "live=running", "lost-name=failed"}, names)
	assert.Eq(t, f.stored(t, finished.ID).Status, run.StatusCompleted)
	assert.Eq(t, f.stored(t, live.ID).Status, run.StatusRunning)
	assert.Eq(t, f.stored(t, "lost").Status, run.StatusFailed)
	assert.Eq(t, f.stored(t, "idle").Status, run.StatusPending)
}

func TestRunner_ResolveClosed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status  string
		wantErr string
	}{
		{run.StatusPending, "still pending"},
		{run.StatusCompleted, ""},
		{run.StatusFailed, ""},
		{run.StatusStopped, ""},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.seed(t, "ws-1", tt.status)

			got, err := f.runner.ResolveClosed(context.Background(), "ws-1")

			if tt.wantErr != "" {
				assert.ErrVal(t, err).Contains(tt.wantErr).Fatal()
				return
			}
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, got.ID, "ws-1")
		})
	}

	t.Run("running_is_declined", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		r := f.started(t, "job")

		_, err := f.runner.ResolveClosed(context.Background(), "job")

		assert.ErrVal(t, err).Contains("still running").Fatal()
		assert.Eq(t, f.stored(t, r.ID).Status, run.StatusRunning)
	})

	t.Run("finished_is_settled_first", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		r := f.started(t, "job")
		f.exit(t, r, 0)

		got, err := f.runner.ResolveClosed(context.Background(), "job")

		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, got.Status, run.StatusCompleted)
		assert.Eq(t, f.stored(t, r.ID).Status, run.StatusCompleted)
	})

	t.Run("not_found", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)

		_, err := f.runner.ResolveClosed(context.Background(), "no-such-id")

		assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
	})
}

func TestRunner_FindOrCreate_createsNew(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		policy task.ContinuePolicy
	}{
		{"default", task.ContinuePolicyDefault},
		{"restart", task.ContinuePolicyRestart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.seed(t, "old-ws", run.StatusCompleted, named("my-task"))

			r, err := f.runner.FindOrCreate(context.Background(), testTask(&task.Config{
				Name:           "my-task",
				ContinuePolicy: tt.policy,
				Source:         task.Source{LocalPath: testutil.GitRepo(t, nil)},
			}))

			assert.ErrVal(t, err).Nil().Fatal()
			assert.NotEq(t, r.ID, "old-ws")
			assert.Eq(t, r.Status, run.StatusPending)
		})
	}
}

func resumeTask(name, srcDir string) *task.Config {
	return testTask(&task.Config{
		Name:           name,
		ContinuePolicy: task.ContinuePolicyResume,
		Source:         task.Source{LocalPath: srcDir},
	})
}

func TestRunner_FindOrCreate_resume(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     string
		wantStatus string
	}{
		{run.StatusCompleted, run.StatusStopped},
		{run.StatusFailed, run.StatusStopped},
		{run.StatusStopped, run.StatusStopped},
		{run.StatusRunning, run.StatusStopped},
		{run.StatusPending, run.StatusPending},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.seed(t, "ws-1", tt.status, named("my-task"))

			r, err := f.runner.FindOrCreate(context.Background(), resumeTask("my-task", t.TempDir()))

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, r.ID, "ws-1")
			assert.Eq(t, r.Status, tt.wantStatus)
			assert.False(t, r.Done)
			assert.Eq(t, f.stored(t, "ws-1").Status, tt.wantStatus)
		})
	}
}

func TestRunner_FindOrCreate_resume_stopsLiveRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	live := f.started(t, "my-task")
	box := f.stored(t, live.ID).Sandbox

	r, err := f.runner.FindOrCreate(context.Background(), resumeTask("my-task", t.TempDir()))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, r.ID, live.ID)
	assert.Eq(t, r.Status, run.StatusStopped)
	_, err = f.boxStatus(t, box)
	assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
}

func TestRunner_FindOrCreate_resume_errors(t *testing.T) {
	t.Parallel()

	t.Run("not_found", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)

		_, err := f.runner.FindOrCreate(context.Background(), resumeTask("nonexistent", t.TempDir()))

		assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
	})

	t.Run("no_name", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)

		_, err := f.runner.FindOrCreate(context.Background(), resumeTask("", t.TempDir()))

		assert.ErrVal(t, err).Contains("requires a task name").Fatal()
	})
}

func TestRunner_FindOrCreate_resume_done(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		sentinel   bool
		wantDone   bool
		wantStatus string
	}{
		{"marked_done", true, true, run.StatusCompleted},
		{"not_marked", false, false, run.StatusStopped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			srcDir := t.TempDir()
			cfg := resumeTask("done-task", srcDir)
			rec := f.seed(t, "ws-done", run.StatusCompleted, named("done-task"))
			testutil.WriteFile(t, filepath.Join(rec.BasePath, "config.yaml"),
				"name: done-task\nsource:\n  local_path: "+srcDir+"\n")
			if tt.sentinel {
				assert.ErrVal(t, rec.Dir().MarkDone(cfg)).Nil().Fatal()
			}

			r, err := f.runner.FindOrCreate(context.Background(), cfg)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, r.ID, "ws-done")
			assert.Eq(t, r.Done, tt.wantDone)
			assert.Eq(t, r.Status, tt.wantStatus)
			assert.Eq(t, testutil.FileExists(rec.Dir().DoneFile()), tt.sentinel)
		})
	}
}

func TestRunner_Refine_rejectsInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prepare func(t *testing.T, f *fixture)
		prompt  string
		wantErr string
	}{
		{
			name:    "empty_prompt",
			prepare: func(t *testing.T, f *fixture) { f.seed(t, "alpha", run.StatusCompleted, named("alpha")) },
			wantErr: "prompt cannot be empty",
		},
		{
			name:    "parent_running",
			prepare: func(t *testing.T, f *fixture) { f.started(t, "alpha") },
			prompt:  "refine task",
			wantErr: "still running",
		},
		{
			name:    "parent_pending",
			prepare: func(t *testing.T, f *fixture) { f.seed(t, "alpha", run.StatusPending, named("alpha")) },
			prompt:  "refine task",
			wantErr: "still pending",
		},
		{
			name:    "parent_not_found",
			prepare: func(*testing.T, *fixture) {},
			prompt:  "refine task",
			wantErr: "not found",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			tt.prepare(t, f)
			before := testutil.DirCount(f.dataDir, "workspaces", "*")

			_, err := f.runner.Refine(context.Background(), "alpha", tt.prompt, "new-task")

			assert.ErrVal(t, err).Contains(tt.wantErr).Fatal()
			assert.Eq(t, testutil.DirCount(f.dataDir, "workspaces", "*"), before)
		})
	}
}

func TestRunner_Refine_returnsChild(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		explicit string
		wantName string
	}{
		{"explicit_name", "child-task", "child-task"},
		{"parent_name", "", "parent-1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			parent := closedParent(t, f, "parent")
			commit(t, parent.Dir().Work(), "feature.go", "package main", "Add feature")
			testutil.WriteFile(t, filepath.Join(parent.Dir().Work(), "left.txt"), "not committed")

			child, err := f.runner.Refine(context.Background(), parent.Name, "refine prompt", tt.explicit)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.NotEq(t, child.ID, parent.ID)
			assert.Eq(t, child.Name, tt.wantName)
			assert.Eq(t, child.ParentID, parent.ID)
			assert.Eq(t, child.Status, run.StatusPending)
			assert.Eq(t, child.BaseRev, parent.BaseRev)
			assert.Eq(t, child.Task.Agent.TaskPrompt, "refine prompt")
			assert.Eq(t, child.Task.Source.PromptFile, "")
			work := child.Dir().Work()
			assert.Eq(t, mustGit(t, "-C", work, "rev-parse", "HEAD"), mustGit(t, "-C", parent.Dir().Work(), "rev-parse", "HEAD"))
			assert.Eq(t, mustGit(t, "-C", work, "log", "--format=%s", "-1"), "Add feature")
			assert.NoPathExists(t, filepath.Join(work, "left.txt"))
			assert.Eq(t, mustGit(t, "-C", work, "remote"), "")
			assert.Eq(t, f.stored(t, child.ID).ParentID, parent.ID)
		})
	}
}

func TestRunner_Refine_carriesSpecFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	spec := filepath.Join(t.TempDir(), "spec.md")
	testutil.WriteFile(t, spec, "the spec")
	parent, err := f.runner.Create(testTask(&task.Config{
		Name:   "job",
		Source: task.Source{LocalPath: testutil.GitRepo(t, nil), SpecFile: spec},
	}))
	assert.ErrVal(t, err).Nil().Fatal()
	closeRun(t, f, parent.ID)

	child, err := f.runner.Refine(context.Background(), parent.ID, "more", "")

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, child.Task.Source.SpecFile, "spec.md")
	assert.Eq(t, testutil.ReadFile(t, child.Dir().TaskFile("spec.md")), "the spec")
}

func TestRunner_Refine_unusualParents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prepare func(t *testing.T, work string) string
	}{
		{"planted_settings", func(t *testing.T, work string) string {
			marker := filepath.Join(t.TempDir(), "ran")
			script := filepath.Join(t.TempDir(), "planted.sh")
			testutil.WriteFile(t, script, "#!/bin/sh\ntouch "+marker+"\n")
			assert.ErrVal(t, os.Chmod(script, 0o755)).Nil().Fatal()
			hook := filepath.Join(work, ".git", "hooks", "post-checkout")
			testutil.WriteFile(t, hook, "#!/bin/sh\ntouch "+marker+"\n")
			assert.ErrVal(t, os.Chmod(hook, 0o755)).Nil().Fatal()
			mustGit(t, "-C", work, "config", "core.fsmonitor", script)
			mustGit(t, "-C", work, "config", "core.hooksPath", filepath.Dir(hook))
			mustGit(t, "-C", work, "config", "gpg.program", script)
			return marker
		}},
		{"packed_refs", func(t *testing.T, work string) string {
			commit(t, work, "feature.go", "package main", "Add feature")
			mustGit(t, "-C", work, "pack-refs", "--all")
			return filepath.Join(t.TempDir(), "never")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			parent := closedParent(t, f, "job")
			marker := tt.prepare(t, parent.Dir().Work())

			child, err := f.runner.Refine(context.Background(), parent.ID, "more", "")

			assert.ErrVal(t, err).Nil().Fatal()
			work := child.Dir().Work()
			assert.Eq(t, mustGit(t, "-C", work, "rev-parse", "HEAD"), mustGit(t, "-C", parent.Dir().Work(), "rev-parse", "HEAD"))
			for _, key := range []string{"core.fsmonitor", "core.hooksPath", "gpg.program"} {
				out, errGet := exec.Command("git", "-C", work, "config", "--local", "--get", key).CombinedOutput()
				assert.ErrVal(t, errGet).NotNil()
				assert.Eq(t, string(out), "")
			}
			assert.NoPathExists(t, filepath.Join(work, ".git", "hooks", "post-checkout"))
			assert.NoPathExists(t, marker)
		})
	}
}

func TestRunner_Create_invalidName_leavesNothing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		reqName string
	}{
		{name: "parent_dir", reqName: ".."},
		{name: "slash", reqName: "a/b"},
		{name: "too_long_is_not_cut", reqName: strings.Repeat("a", 41)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)

			_, err := f.runner.Create(testTask(&task.Config{
				Name:   tt.reqName,
				Source: task.Source{LocalPath: testutil.GitRepo(t, nil)},
			}))

			assert.ErrVal(t, err).Contains("invalid workspace name '" + tt.reqName + "'").Fatal()
			assert.Eq(t, testutil.DirCount(f.dataDir, "workspaces", "*"), 0)
			list, err := f.store.List()
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Len(t, list, 0)
		})
	}
}

func TestRunner_Create_takenLongName_isCutToFitSuffix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		size int
	}{
		{name: "39_chars", size: 39},
		{name: "40_chars", size: 40},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			src := testutil.GitRepo(t, nil)
			name := strings.Repeat("a", tt.size)
			cfg := func() *task.Config {
				return testTask(&task.Config{Name: name, Source: task.Source{LocalPath: src}})
			}
			_, err := f.runner.Create(cfg())
			assert.ErrVal(t, err).Nil().Fatal()

			second, err := f.runner.Create(cfg())

			assert.ErrVal(t, err).Nil().Fatal()
			assert.True(t, len(second.Name) <= namegen.MaxNameLength)
			assert.True(t, strings.HasSuffix(second.Name, "-1"))
			assert.ErrVal(t, namegen.Validate("workspace name", second.Name)).Nil()
			assert.Eq(t, f.stored(t, second.ID).Name, second.Name)
		})
	}
}

func closedParent(t *testing.T, f *fixture, name string) *run.Run {
	t.Helper()
	r, err := f.runner.Create(testTask(&task.Config{Name: name, Source: task.Source{LocalPath: testutil.GitRepo(t, nil)}}))
	assert.ErrVal(t, err).Nil().Fatal()
	closeRun(t, f, r.ID)
	return r
}

func closeRun(t *testing.T, f *fixture, id string) {
	t.Helper()
	err := f.store.Update(id, func(rec *run.Record) error {
		rec.Status = run.StatusCompleted
		return nil
	})
	assert.ErrVal(t, err).Nil().Fatal()
}

func TestRunner_Refine_childGetsOwnName(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	parent := closedParent(t, f, "job")
	ctx := context.Background()

	first, err := f.runner.Refine(ctx, parent.ID, "more", "")
	assert.ErrVal(t, err).Nil().Fatal()
	second, err := f.runner.Refine(ctx, parent.ID, "more", "")
	assert.ErrVal(t, err).Nil().Fatal()
	third, err := f.runner.Refine(ctx, parent.ID, "more", "job-1")
	assert.ErrVal(t, err).Nil().Fatal()

	assert.Eq(t, first.Name, "job-1")
	assert.Eq(t, second.Name, "job-2")
	assert.Eq(t, third.Name, "job-1-1")
	assert.Eq(t, first.Task.Name, "job-1")
	assert.Eq(t, f.stored(t, second.ID).Name, "job-2")
}

func TestRunner_Refine_invalidName_leavesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	parent := closedParent(t, f, "job")

	_, err := f.runner.Refine(context.Background(), parent.ID, "more", "a/b")

	assert.ErrVal(t, err).Contains("invalid workspace name 'a/b'").Fatal()
	assert.Eq(t, testutil.DirCount(f.dataDir, "workspaces", "*"), 1)
	list, err := f.store.List()
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, list, 1)
}
