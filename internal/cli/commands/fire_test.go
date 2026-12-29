// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
	"github.com/i-zaitsev/pkg/cmd"
)

func TestFireCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		args      []string
		wantRepo  string
		wantWork  string
		wantDo    string
		wantModel string
		wantBatch string
	}{
		{"long_flags", []string{"--repo", "/tmp/repo", "--work", "task.md"}, "/tmp/repo", "task.md", "", "", ""},
		{"short_flags", []string{"-r", "/tmp/repo", "-w", "task.md"}, "/tmp/repo", "task.md", "", "", ""},
		{"with_model", []string{"-r", "/tmp/repo", "-w", "task.md", "-m", "claude-sonnet-4-6"}, "/tmp/repo", "task.md", "", "claude-sonnet-4-6", ""},
		{"with_batch", []string{"-r", "/tmp/repo", "-w", "task.md", "-b", "my-batch"}, "/tmp/repo", "task.md", "", "", "my-batch"},
		{"with_do", []string{"-r", "/tmp/repo", "--do", "fix it"}, "/tmp/repo", "", "fix it", "", ""},
		{"do_only", []string{"--repo", "/tmp/repo", "--do", "merge patches"}, "/tmp/repo", "", "merge patches", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdFire)
			assert.ErrVal(t, cmd.Parse(tc.args)).Nil().Fatal()
			assert.Eq(t, cmd.repo, tc.wantRepo)
			assert.Eq(t, cmd.work, tc.wantWork)
			assert.Eq(t, cmd.do, tc.wantDo)
			assert.Eq(t, cmd.model, tc.wantModel)
			assert.Eq(t, cmd.batchID, tc.wantBatch)
		})
	}
}

func TestFireCmd_Parse_Provider(t *testing.T) {
	t.Parallel()
	cmd := new(cmdFire)
	assert.ErrVal(t, cmd.Parse([]string{"-r", "/tmp/repo", "--provider", "openai"})).Nil().Fatal()
	assert.Eq(t, cmd.provider, "openai")
}

func TestFireCmd_Parse_DoAndWorkConflict(t *testing.T) {
	t.Parallel()
	c := new(cmdFire)
	err := c.Parse([]string{"-r", "/tmp/repo", "--do", "fix", "-w", "task.md"})
	assert.ErrVal(t, err).As(new(*cmd.ErrArgMutuallyExclusive)).Fatal()
}

func TestFireCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdFire) })
}

func TestFireCmd_Run(t *testing.T) {
	t.Parallel()

	t.Run("detach", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		srcDir := testutil.GitRepo(t, nil)
		workFile := filepath.Join(t.TempDir(), "task.md")
		testutil.WriteFile(t, workFile, "do the thing")

		cmd := &cmdFire{repo: srcDir, work: workFile}
		assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
		assert.ContainsAll(t, setup.stdout.String(), "Started workspace:", "View logs:")
	})

	t.Run("with_do", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		srcDir := testutil.GitRepo(t, nil)

		cmd := &cmdFire{repo: srcDir, do: "just do it"}
		assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
		assert.ContainsAll(t, setup.stdout.String(), "Started workspace:", "View logs:")
	})

	t.Run("with_batch", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		srcDir := testutil.GitRepo(t, nil)
		workFile := filepath.Join(t.TempDir(), "task.md")
		testutil.WriteFile(t, workFile, "do the thing")

		cmd := &cmdFire{repo: srcDir, work: workFile, batchID: "test-batch"}
		assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
		assert.ContainsAll(t, setup.stdout.String(), "Started workspace:", "Batch: test-batch")
	})

	t.Run("with_batch_records_only_the_run", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		workFile := filepath.Join(t.TempDir(), "sub", "task.md")
		testutil.WriteFile(t, workFile, "do the thing")

		cmd := &cmdFire{repo: testutil.GitRepo(t, nil), work: workFile, batchID: "test-batch"}
		assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()

		records, err := setup.store.List()
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Len(t, records, 1)
		rec, err := batch.LoadRecord(setup.dataDir, "test-batch")
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, rec.Entries, []batch.Entry{{WorkspaceID: records[0].ID}})
	})
}

func TestFireCmd_ResolveWork_SingleFile(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "task.md"), "do the thing")

	// changing directory to test that resolveWork returns an absolute path
	// when a relative task path is provided which avoid the issue of not being
	// able to copy the prompt into workspace where containerized agent can
	// access it
	t.Chdir(dir)

	got, err := resolveWork("./task.md")

	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, filepath.IsAbs(got))
	data, _ := os.ReadFile(got)
	assert.Eq(t, string(data), "do the thing")
}

func TestFireCmd_ResolveWork_Directory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "a.md"), "first")
	testutil.WriteFile(t, filepath.Join(dir, "b.md"), "second")

	got, err := resolveWork(dir)

	assert.ErrVal(t, err).Nil().Fatal()
	data, _ := os.ReadFile(got)
	content := string(data)
	assert.ContainsAll(t, content, "a.md", "first", "b.md", "second")
}

func TestFireCmd_IsRepoURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		input string
		want  bool
	}{
		{"/tmp/repo", false},
		{"./relative/path", false},
		{"../parent", false},
		{"https://github.com/user/repo.git", true},
		{"http://github.com/user/repo", true},
		{"git@github.com:user/repo.git", true},
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			assert.Eq(t, isRepoURL(tc.input), tc.want)
		})
	}
}

func TestFireCmd_Run_relativeRepo_batchRecordsAbsoluteSource(t *testing.T) {
	setup := newCmdTestSetup(t)
	repo := testutil.GitRepo(t, nil)
	t.Chdir(filepath.Dir(repo))

	cmd := &cmdFire{repo: "./" + filepath.Base(repo), do: "just do it", batchID: "test-batch"}
	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()

	rec, err := batch.LoadRecord(setup.dataDir, "test-batch")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, filepath.IsAbs(rec.SourceDir))
	assert.Eq(t, rec.SourceDir, repo)
}

func TestStartsFrom_namesTheHeadOfTheSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		command func(t *testing.T, src string) cli.Command
	}{
		{"fire", func(_ *testing.T, src string) cli.Command {
			return &cmdFire{repo: src, do: "just do it"}
		}},
		{"run", func(t *testing.T, src string) cli.Command {
			return &cmdRun{taskPath: writeSourceTask(t, src), detach: true}
		}},
		{"create", func(t *testing.T, src string) cli.Command {
			return &cmdCreate{taskPath: writeSourceTask(t, src)}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			src := testutil.GitRepo(t, map[string]string{"main.go": "package main"})
			testutil.WriteFile(t, filepath.Join(src, "main.go"), "package main // dirty")
			head := mustGit(t, src, "rev-parse", "--short=7", "HEAD")

			err := tt.command(t, src).Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Contains(t, setup.stdout.String(), "- Starts from: "+head+" of "+src+"\n")
		})
	}
}

func writeSourceTask(t *testing.T, src string) string {
	t.Helper()
	return testutil.WriteTaskFile(t, filepath.Join(t.TempDir(), "task.yaml"), &task.Config{
		Name:   "job",
		Source: task.Source{LocalPath: src},
	})
}
