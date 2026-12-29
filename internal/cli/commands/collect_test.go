// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestCollectCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want cmdCollect
	}{
		{"name_only", []string{"ws-1"}, cmdCollect{nameOrID: "ws-1", dir: "."}},
		{"dir", []string{"--dir", "out", "ws-1"}, cmdCollect{nameOrID: "ws-1", dir: "out"}},
		{"batch", []string{"--batch", "b1"}, cmdCollect{batchID: "b1", dir: "."}},
		{"batch_dir", []string{"--batch", "b1", "--dir", "out"}, cmdCollect{batchID: "b1", dir: "out"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdCollect)

			assert.ErrVal(t, cmd.Parse(tt.args)).Nil().Fatal()

			assert.Eq(t, *cmd, tt.want)
		})
	}
}

func TestCollectCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdCollect) })
}

func TestCollectCmd_Parse_wrongArguments_fail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"flag_after_name", []string{"ws-1", "--dir", "out"},
			`collect: unexpected argument "--dir" after the name: flags go first`},
		{"name_and_batch", []string{"--batch", "b1", "ws-1"}, "collect: a name and --batch cannot go together"},
		{"removed_repo", []string{"--repo", "/tmp/repo", "ws-1"}, "flag provided but not defined"},
		{"removed_branch", []string{"--branch", "feat/x", "ws-1"}, "flag provided but not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.ErrVal(t, new(cmdCollect).Parse(tt.args)).Contains(tt.want).Fatal()
		})
	}
}

// newCollectSetup returns a test setup whose env cannot create a runner, so a
// test fails if collect talks to the runtime.
func newCollectSetup(t *testing.T) *cmdTestSetup {
	t.Helper()
	setup := newCmdTestSetup(t)
	setup.env.SetNewRunner(func() (*run.Runner, error) {
		return nil, errors.New("collect must not create a runner")
	})
	return setup
}

func TestCollectCmd_Run_copiesAllFilesButGit(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	rec := setup.seed(t, "ws-1", "completed", nil)
	setup.commitWork(t, rec, 1)
	work := rec.Dir().Work()
	testutil.WriteFile(t, filepath.Join(work, "ws-1-0.txt"), "changed")
	testutil.WriteFile(t, filepath.Join(work, "untracked.txt"), "new")
	testutil.WriteFile(t, filepath.Join(work, "CLAUDE.md"), "project rules")
	testutil.WriteFile(t, filepath.Join(work, ".gitignore"), "bin/\n")
	testutil.WriteFile(t, filepath.Join(work, "bin", "app"), "binary")
	testutil.WriteFile(t, filepath.Join(work, ".github", "workflows", "ci.yml"), "on: push")
	testutil.WriteFile(t, filepath.Join(work, "vendor", "lib", ".git", "config"), "nested")
	testutil.WriteFile(t, filepath.Join(work, "vendor", "lib", "lib.go"), "package lib")
	assert.ErrVal(t, os.Symlink("untracked.txt", filepath.Join(work, "link"))).Nil().Fatal()
	assert.ErrVal(t, syscall.Mkfifo(filepath.Join(work, "pipe"), 0o644)).Nil().Fatal()
	dir := t.TempDir()

	err := (&cmdCollect{nameOrID: "ws-1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	target := filepath.Join(dir, "ws-1-name")
	assert.Eq(t, setup.stdout.String(), "Copied 7 file(s) of ws-1-name to "+target+"\n")
	files := map[string]string{
		"ws-1-0.txt":               "changed",
		"untracked.txt":            "new",
		"CLAUDE.md":                "project rules",
		".gitignore":               "bin/\n",
		"bin/app":                  "binary",
		".github/workflows/ci.yml": "on: push",
		"vendor/lib/lib.go":        "package lib",
	}
	for name, want := range files {
		assert.Eq(t, testutil.ReadFile(t, filepath.Join(target, name)), want)
	}
	for _, name := range []string{".git", "vendor/lib/.git", "link", "pipe"} {
		assert.NoPathExists(t, filepath.Join(target, name))
	}
	assert.Eq(t, setup.stored(t, "ws-1").Status, run.StatusCompleted)
}

func TestCollectCmd_Run_relativeDir_isShownFromHere(t *testing.T) {
	setup := newCollectSetup(t)
	rec := setup.seed(t, "ws-1", "completed", nil)
	testutil.WriteFile(t, filepath.Join(rec.Dir().Work(), "a.txt"), "a")
	t.Chdir(t.TempDir())

	err := (&cmdCollect{nameOrID: "ws-1", dir: "."}).Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, setup.stdout.String(), "Copied 1 file(s) of ws-1-name to ./ws-1-name\n")
	assert.Eq(t, testutil.ReadFile(t, filepath.Join("ws-1-name", "a.txt")), "a")
}

func TestCollectCmd_Run_gitIsNotRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		damage func(t *testing.T, work string)
	}{
		{"gpg_program", func(t *testing.T, work string) {
			mustGit(t, work, "config", "gpg.program", filepath.Join(work, "evil.sh"))
			mustGit(t, work, "config", "core.fsmonitor", filepath.Join(work, "evil.sh"))
		}},
		{"damaged_repository", func(t *testing.T, work string) {
			assert.ErrVal(t, os.RemoveAll(filepath.Join(work, ".git", "objects"))).Nil().Fatal()
			testutil.WriteFile(t, filepath.Join(work, ".git", "HEAD"), "garbage")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newCollectSetup(t)
			rec := setup.seed(t, "ws-1", "completed", nil)
			setup.commitWork(t, rec, 2)
			work := rec.Dir().Work()
			marker := filepath.Join(t.TempDir(), "ran")
			testutil.WriteFile(t, filepath.Join(work, "evil.sh"), "#!/bin/sh\ntouch "+marker+"\n")
			assert.ErrVal(t, os.Chmod(filepath.Join(work, "evil.sh"), 0o755)).Nil().Fatal()
			tt.damage(t, work)
			dir := t.TempDir()

			err := (&cmdCollect{nameOrID: "ws-1", dir: dir}).Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, testutil.DirCount(filepath.Join(dir, "ws-1-name"), "*"), 3)
			assert.NoPathExists(t, marker)
		})
	}
}

func TestCollectCmd_Run_noFiles_leavesAnEmptyFolder(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	setup.commitWork(t, setup.seed(t, "ws-1", "completed", nil), 0)
	dir := t.TempDir()

	err := (&cmdCollect{nameOrID: "ws-1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	target := filepath.Join(dir, "ws-1-name")
	assert.Eq(t, setup.stdout.String(), "No files in workspace ws-1-name: "+target+" is empty.\n")
	entries, errDir := os.ReadDir(target)
	assert.ErrVal(t, errDir).Nil().Fatal()
	assert.Len(t, entries, 0)
}

func TestCollectCmd_Run_unreadableFile_keepsWhatWasCopied(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	rec := setup.seed(t, "ws-1", "completed", nil)
	work := rec.Dir().Work()
	testutil.WriteFile(t, filepath.Join(work, "a.txt"), "a")
	testutil.WriteFile(t, filepath.Join(work, "b.txt"), "b")
	testutil.WriteFile(t, filepath.Join(work, "c.txt"), "c")
	testutil.WriteFile(t, filepath.Join(work, "d.txt"), "d")
	assert.ErrVal(t, os.Chmod(filepath.Join(work, "c.txt"), 0o000)).Nil().Fatal()
	dir := t.TempDir()

	err := (&cmdCollect{nameOrID: "ws-1", dir: dir}).Run(setup.env)

	target := filepath.Join(dir, "ws-1-name")
	assert.ErrVal(t, err).Contains("collect: the copy of ws-1-name failed: ").Fatal()
	assert.ContainsAll(t, err.Error(), "permission denied",
		"\n"+target+" holds the 2 file(s) copied so far. Nothing was removed: move it away before the next try.")
	assert.Eq(t, testutil.DirCount(target, "*"), 2)
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(target, "b.txt")), "b")
	assert.Eq(t, setup.stdout.String(), "")
}

func TestCollectCmd_Run_refused_writesNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, s *cmdTestSetup) string
		want    string
	}{
		{
			name: "running",
			prepare: func(t *testing.T, s *cmdTestSetup) string {
				s.commitWork(t, s.seed(t, "ws-1", run.StatusRunning, nil), 1)
				return filepath.Join(t.TempDir(), "out")
			},
			want: "collect: workspace ws-1-name is still running: wait for it, or run dwoe stop ws-1-name",
		},
		{
			name: "pending",
			prepare: func(t *testing.T, s *cmdTestSetup) string {
				s.seed(t, "ws-1", run.StatusPending, nil)
				return filepath.Join(t.TempDir(), "out")
			},
			want: "collect: workspace ws-1-name has not run yet",
		},
		{
			name: "not_found",
			prepare: func(t *testing.T, _ *cmdTestSetup) string {
				return filepath.Join(t.TempDir(), "out")
			},
			want: "ws-1",
		},
		{
			name: "invalid_name",
			prepare: func(t *testing.T, s *cmdTestSetup) string {
				s.commitWork(t, s.seed(t, "ws-1", "completed", nil), 1)
				rec := s.stored(t, "ws-1")
				rec.Name = "../escape"
				s.save(t, rec)
				return filepath.Join(t.TempDir(), "out")
			},
			want: "invalid workspace name '../escape'",
		},
		{
			name: "inside_data_dir",
			prepare: func(t *testing.T, s *cmdTestSetup) string {
				s.commitWork(t, s.seed(t, "ws-1", "completed", nil), 1)
				return filepath.Join(s.dataDir, "out")
			},
			want: "is inside the dwoe data directory",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newCollectSetup(t)
			dir := tt.prepare(t, setup)

			err := (&cmdCollect{nameOrID: "ws-1", dir: dir}).Run(setup.env)

			assert.ErrVal(t, err).Contains(tt.want).Fatal()
			assert.NoPathExists(t, dir)
			assert.Eq(t, setup.stdout.String(), "")
		})
	}
}

func TestCollectCmd_Run_insideDataDir_namesTheTarget(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	setup.seed(t, "ws-1", "completed", nil)

	err := (&cmdCollect{nameOrID: "ws-1", dir: setup.dataDir}).Run(setup.env)

	assert.ErrVal(t, err).Contains(
		"collect: the target " + filepath.Join(setup.dataDir, "ws-1-name") + " is inside the dwoe data directory").Fatal()
	assert.NoPathExists(t, filepath.Join(setup.dataDir, "ws-1-name"))
}

func TestCollectCmd_Run_targetExists_isRefusedAndUnchanged(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	rec := setup.seed(t, "ws-1", "completed", nil)
	testutil.WriteFile(t, filepath.Join(rec.Dir().Work(), "mine.txt"), "theirs")
	dir := t.TempDir()
	target := filepath.Join(dir, "ws-1-name")
	testutil.WriteFile(t, filepath.Join(target, "mine.txt"), "mine")

	err := (&cmdCollect{nameOrID: "ws-1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Contains(
		"collect: " + target + " exists. Nothing written. Move it away or pass --dir.").Fatal()
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(target, "mine.txt")), "mine")
	assert.Eq(t, testutil.DirCount(target, "*"), 1)
}

func TestCollectCmd_Run_Batch(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	ok := setup.seed(t, "ws-ok", "completed", nil)
	testutil.WriteFile(t, filepath.Join(ok.Dir().Work(), "a.txt"), "a")
	testutil.WriteFile(t, filepath.Join(ok.Dir().Work(), "b.txt"), "b")
	setup.seed(t, "ws-empty", "completed", nil)
	there := setup.seed(t, "ws-there", "completed", nil)
	testutil.WriteFile(t, filepath.Join(there.Dir().Work(), "c.txt"), "c")
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "ws-there-name", "mine.txt"), "mine")
	rec := &batch.Record{ID: "b1", Entries: []batch.Entry{
		{TaskFile: "task-ok.yaml", WorkspaceID: "ws-ok"},
		{TaskFile: "task-empty.yaml", WorkspaceID: "ws-empty"},
		{TaskFile: "task-there.yaml", WorkspaceID: "ws-there"},
	}}
	assert.ErrVal(t, batch.SaveRecord(setup.env.DataDir(), rec)).Nil().Fatal()

	err := (&cmdCollect{batchID: "b1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Contains("collect: 1 of 3 run(s) were not copied").Fatal()
	assert.Eq(t, setup.stdout.String(), "Copies of batch b1:\n"+
		" ws-ok-name     task-ok.yaml    2 file(s)\n"+
		" ws-empty-name  task-empty.yaml no files\n"+
		" ws-there-name  task-there.yaml failed: "+filepath.Join(dir, "ws-there-name")+
		" exists. Nothing written. Move it away or pass --dir.\n"+
		"\n"+
		"Copied 1 of 3 into "+dir+"\n")
	assert.Eq(t, testutil.DirCount(filepath.Join(dir, "ws-ok-name"), "*"), 2)
	assert.PathExists(t, filepath.Join(dir, "ws-empty-name"))
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(dir, "ws-there-name", "mine.txt")), "mine")
	assert.Eq(t, testutil.DirCount(filepath.Join(dir, "ws-there-name"), "*"), 1)
}

func TestCollectCmd_Run_Batch_allCopied_succeeds(t *testing.T) {
	t.Parallel()
	setup := newCollectSetup(t)
	ok := setup.seed(t, "ws-ok", "completed", nil)
	testutil.WriteFile(t, filepath.Join(ok.Dir().Work(), "a.txt"), "a")
	setup.seed(t, "ws-empty", "completed", nil)
	rec := &batch.Record{ID: "b1", Entries: []batch.Entry{
		{WorkspaceID: "ws-ok"},
		{WorkspaceID: "ws-empty"},
	}}
	assert.ErrVal(t, batch.SaveRecord(setup.env.DataDir(), rec)).Nil().Fatal()
	dir := t.TempDir()

	err := (&cmdCollect{batchID: "b1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.PathExists(t, filepath.Join(dir, "ws-ok-name", "a.txt"))
	assert.PathExists(t, filepath.Join(dir, "ws-empty-name"))
}
