// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/state"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
	"github.com/i-zaitsev/pkg/cmd"
)

func TestMain(m *testing.M) {
	provider.RegisterDefaultProviders()
	os.Exit(m.Run())
}

const blockEnv = "TEST_BLOCK"

type cmdTestSetup struct {
	env     *cli.Env
	stdout  *bytes.Buffer
	stderr  *bytes.Buffer
	dataDir string
	store   *state.Store
	rt      *sandbox.LocalRuntime
	script  sandbox.Work
}

func newCmdTestSetup(t *testing.T) *cmdTestSetup {
	t.Helper()
	s := &cmdTestSetup{
		stdout:  new(bytes.Buffer),
		stderr:  new(bytes.Buffer),
		dataDir: t.TempDir(),
		script:  exitWith(0, ""),
	}
	s.store = state.NewStore(s.dataDir)
	s.rt = sandbox.NewLocalRuntime(s.work)
	s.env = cli.NewEnv(s.stdout, s.stderr)
	s.env.SetDataDir(s.dataDir)
	s.env.SetNewViewer(func() *run.Viewer {
		return run.NewViewer(s.dataDir, s.store)
	})
	s.env.SetNewRunner(func() (*run.Runner, error) {
		return run.NewRunner(s.dataDir, s.store, s.rt), nil
	})
	t.Cleanup(s.removeSandboxes)
	return s
}

func (s *cmdTestSetup) work(ctx context.Context, spec sandbox.Spec, out io.Writer) int {
	if spec.Env[blockEnv] != "" {
		<-ctx.Done()
		return 137
	}
	return s.script(ctx, spec, out)
}

func (s *cmdTestSetup) removeSandboxes() {
	records, err := s.store.List()
	if err != nil {
		return
	}
	for _, rec := range records {
		if rec.Sandbox != "" {
			_ = s.rt.Remove(context.Background(), rec.Sandbox)
		}
	}
}

func exitWith(code int, logs string) sandbox.Work {
	return func(_ context.Context, _ sandbox.Spec, out io.Writer) int {
		_, _ = io.WriteString(out, logs)
		return code
	}
}

func (s *cmdTestSetup) save(t *testing.T, rec *run.Record) {
	t.Helper()
	assert.ErrVal(t, s.store.Save(rec)).Nil().Fatal()
}

func (s *cmdTestSetup) seed(t *testing.T, id, status string, created *time.Time) *run.Record {
	t.Helper()
	return s.seedNamed(t, id, id+"-name", status, created)
}

func (s *cmdTestSetup) seedNamed(t *testing.T, id, name, status string, created *time.Time) *run.Record {
	t.Helper()
	rec := &run.Record{ID: id, Name: name, Status: status, CreatedAt: created}
	rec.BasePath = testutil.RunDir(t, s.dataDir, id, name)
	s.save(t, rec)
	return rec
}

func (s *cmdTestSetup) seedRunning(t *testing.T, id string, created *time.Time) *run.Record {
	t.Helper()
	rec := s.seed(t, id, run.StatusRunning, created)
	rec.Sandbox = "box-" + id
	s.save(t, rec)
	err := s.rt.Start(context.Background(), sandbox.Spec{
		Name:   rec.Sandbox,
		LogDir: rec.Dir().Logs(),
		Env:    map[string]string{blockEnv: "1"},
	})
	assert.ErrVal(t, err).Nil().Fatal()
	return rec
}

func (s *cmdTestSetup) stored(t *testing.T, id string) *run.Record {
	t.Helper()
	rec, err := s.store.Load(id)
	assert.ErrVal(t, err).Nil().Fatal()
	return rec
}

func (s *cmdTestSetup) count(t *testing.T) int {
	t.Helper()
	records, err := s.store.List()
	assert.ErrVal(t, err).Nil().Fatal()
	return len(records)
}

func writeExit(t *testing.T, rec *run.Record, code int) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(rec.Dir().Logs(), sandbox.ExitFile), fmt.Sprintf("%d\n", code))
}

func writeLog(t *testing.T, rec *run.Record, content string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(rec.Dir().Logs(), sandbox.LogFile), content)
}

func writeTaskFile(t *testing.T, dir, name string) string {
	t.Helper()
	return testutil.WriteTaskFile(t, filepath.Join(dir, "task.yaml"), &task.Config{
		Name:   name,
		Source: task.Source{LocalPath: testutil.GitRepo(t, nil)},
	})
}

func writeBatchTaskFile(t *testing.T, dir, taskName, srcDir string) string {
	t.Helper()
	return testutil.WriteBatchTaskFile(t, dir, &task.Config{
		Name:   taskName,
		Source: task.Source{LocalPath: srcDir},
	})
}

func checkParseFails(t *testing.T, newCmd func() cli.Command) {
	t.Helper()
	t.Run("nil_args", func(t *testing.T) {
		t.Parallel()
		assert.ErrVal(t, newCmd().Parse(nil)).As(new(*cmd.ErrArgMissing)).Fatal()
	})
	t.Run("empty_args", func(t *testing.T) {
		t.Parallel()
		assert.ErrVal(t, newCmd().Parse([]string{})).As(new(*cmd.ErrArgMissing)).Fatal()
	})
	t.Run("bad_flag", func(t *testing.T) {
		t.Parallel()
		assert.ErrVal(t, newCmd().Parse([]string{"-badflag"})).Contains("flag provided but not defined").Fatal()
	})
}

func createDoneWorkspaceTask(t *testing.T, setup *cmdTestSetup, srcDir string) string {
	t.Helper()
	rec := setup.seedNamed(t, "ws-done", "done-task", run.StatusCompleted, nil)

	taskYAML := fmt.Sprintf(
		"name: done-task\ncontinue_policy: resume\nsource:\n  local_path: %s\n", srcDir,
	)
	testutil.WriteFile(t, filepath.Join(rec.BasePath, "config.yaml"), taskYAML)

	cfg := task.NewFrom(&task.Config{
		Name:   "done-task",
		Source: task.Source{LocalPath: srcDir},
	}, task.NewGlobal())
	assert.ErrVal(t, rec.Dir().MarkDone(cfg)).Nil().Fatal()

	taskFile := filepath.Join(t.TempDir(), "task.yaml")
	testutil.WriteFile(t, taskFile, taskYAML)
	return taskFile
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitRepo returns a new repository with one commit, to use as a source or as
// a target of collected work.
func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustGit(t, dir, "init", "--quiet", "--initial-branch", "main")
	mustGit(t, dir, "config", "user.name", "Owner")
	mustGit(t, dir, "config", "user.email", "owner@test.dev")
	mustGit(t, dir, "commit", "--quiet", "--allow-empty", "-m", "initial")
	return dir
}

// commitWork makes the workspace of rec a repository with a baseline and the
// given number of commits on top, and records the baseline in rec.
func (s *cmdTestSetup) commitWork(t *testing.T, rec *run.Record, commits int) {
	t.Helper()
	dir := rec.Dir().Work()
	mustGit(t, dir, "init", "--quiet", "--initial-branch", "main")
	mustGit(t, dir, "config", "user.name", "Agent")
	mustGit(t, dir, "config", "user.email", "agent@test.dev")
	mustGit(t, dir, "commit", "--quiet", "--allow-empty", "-m", "baseline")
	rec.BaseRev = mustGit(t, dir, "rev-parse", "HEAD")
	for i := range commits {
		name := fmt.Sprintf("%s-%d.txt", rec.ID, i)
		testutil.WriteFile(t, filepath.Join(dir, name), "work")
		mustGit(t, dir, "add", name)
		mustGit(t, dir, "commit", "--quiet", "-m", "work on "+name)
	}
	s.save(t, rec)
}
