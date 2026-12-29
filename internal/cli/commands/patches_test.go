// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestPatchesCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want cmdPatches
	}{
		{"name_only", []string{"ws-1"}, cmdPatches{nameOrID: "ws-1", dir: "patches"}},
		{"dir", []string{"--dir", "/tmp/out", "my-ws"}, cmdPatches{nameOrID: "my-ws", dir: "/tmp/out"}},
		{"mbox", []string{"--mbox", "ws-1"}, cmdPatches{nameOrID: "ws-1", dir: "patches", mbox: true}},
		{"batch", []string{"--batch", "abc-123"}, cmdPatches{batchID: "abc-123", dir: "patches"}},
		{
			"batch_dir_mbox",
			[]string{"--batch", "abc-123", "--dir", "out", "--mbox"},
			cmdPatches{batchID: "abc-123", dir: "out", mbox: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdPatches)

			assert.ErrVal(t, cmd.Parse(tt.args)).Nil().Fatal()

			assert.Eq(t, *cmd, tt.want)
		})
	}
}

func TestPatchesCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdPatches) })
}

func TestPatchesCmd_Parse_wrongArguments_fail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"flag_after_name", []string{"ws-1", "--mbox"},
			`patches: unexpected argument "--mbox" after the name: flags go first`},
		{"two_names", []string{"ws-1", "ws-2"}, `patches: unexpected argument "ws-2" after the name: flags go first`},
		{"name_and_batch", []string{"--batch", "b1", "ws-1"}, "patches: a name and --batch cannot go together"},
		{"removed_repo", []string{"--repo", "/tmp/repo", "ws-1"}, "flag provided but not defined"},
		{"removed_branch", []string{"--branch", "feat/x", "ws-1"}, "flag provided but not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := new(cmdPatches).Parse(tt.args)
			assert.ErrVal(t, err).Contains(tt.want).Fatal()
		})
	}
}

// newPatchesSetup returns a test setup whose env cannot create a runner, so a
// test fails if patches talks to the runtime.
func newPatchesSetup(t *testing.T) *cmdTestSetup {
	t.Helper()
	setup := newCmdTestSetup(t)
	setup.env.SetNewRunner(func() (*run.Runner, error) {
		return nil, errors.New("patches must not create a runner")
	})
	return setup
}

func TestPatchesCmd_Run_Single(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		mbox      bool
		wantTo    string
		wantApply string
		wantFiles string
		wantCount int
	}{
		{"patch_files", false, "ws-1-name", "ws-1-name/*.patch", filepath.Join("ws-1-name", "*.patch"), 3},
		{"mbox", true, "ws-1-name.mbox", "ws-1-name.mbox", "ws-1-name.mbox", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newPatchesSetup(t)
			setup.commitWork(t, setup.seed(t, "ws-1", "completed", nil), 3)
			dir := filepath.Join(t.TempDir(), "out")
			cmd := &cmdPatches{nameOrID: "ws-1", dir: dir, mbox: tt.mbox}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, setup.stdout.String(),
				"Wrote 3 patch(es) of ws-1-name to "+filepath.Join(dir, tt.wantTo)+"\n"+
					"Apply with: git am "+filepath.Join(dir, tt.wantApply)+"\n"+
					"Only commits are exported. For files that were not committed: dwoe collect ws-1-name\n")
			assert.Eq(t, testutil.DirCount(dir, tt.wantFiles), tt.wantCount)

			target := gitRepo(t)
			files, errGlob := filepath.Glob(filepath.Join(dir, tt.wantFiles))
			assert.ErrVal(t, errGlob).Nil().Fatal()
			mustGit(t, target, append([]string{"am"}, files...)...)
			assert.Eq(t, mustGit(t, target, "rev-list", "--count", "HEAD"), "4")
		})
	}
}

func TestPatchesCmd_Run_exitFile_countsAsClosed(t *testing.T) {
	t.Parallel()
	setup := newPatchesSetup(t)
	rec := setup.seed(t, "ws-1", run.StatusRunning, nil)
	setup.commitWork(t, rec, 1)
	writeExit(t, rec, 0)
	dir := t.TempDir()

	err := (&cmdPatches{nameOrID: "ws-1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, testutil.DirCount(dir, "ws-1-name", "*.patch"), 1)
	assert.Eq(t, setup.stored(t, "ws-1").Status, run.StatusRunning)
}

func TestPatchesCmd_Run_noCommits_writesNothing(t *testing.T) {
	t.Parallel()
	for _, mbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("mbox=%v", mbox), func(t *testing.T) {
			t.Parallel()
			setup := newPatchesSetup(t)
			setup.commitWork(t, setup.seed(t, "ws-1", "completed", nil), 0)
			dir := filepath.Join(t.TempDir(), "out")
			cmd := &cmdPatches{nameOrID: "ws-1", dir: dir, mbox: mbox}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, setup.stdout.String(), "No commits in workspace ws-1-name.\n")
			assert.NoPathExists(t, dir)
		})
	}
}

func TestPatchesCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newPatchesSetup(t)
	cmd := &cmdPatches{nameOrID: "no-such", dir: t.TempDir()}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}

func TestPatchesCmd_Run_refused_writesNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, s *cmdTestSetup)
		want    []string
	}{
		{
			name: "running",
			prepare: func(t *testing.T, s *cmdTestSetup) {
				s.commitWork(t, s.seed(t, "ws-1", run.StatusRunning, nil), 1)
			},
			want: []string{"patches: workspace ws-1-name is still running: wait for it, or run dwoe stop ws-1-name"},
		},
		{
			name: "pending",
			prepare: func(t *testing.T, s *cmdTestSetup) {
				s.seed(t, "ws-1", run.StatusPending, nil)
			},
			want: []string{"patches: workspace ws-1-name has not run yet"},
		},
		{
			name: "invalid_name",
			prepare: func(t *testing.T, s *cmdTestSetup) {
				s.commitWork(t, s.seedNamed(t, "ws-1", "ws-1-name", "completed", nil), 1)
				rec := s.stored(t, "ws-1")
				rec.Name = "../escape"
				s.save(t, rec)
			},
			want: []string{"invalid workspace name '../escape'"},
		},
		{
			name: "unreadable",
			prepare: func(t *testing.T, s *cmdTestSetup) {
				s.seed(t, "ws-1", "completed", nil)
			},
			want: []string{
				"patches: cannot read the commits of ws-1-name: ",
				"\nTake the files instead: dwoe collect ws-1-name",
			},
		},
		{
			name: "merge_commit",
			prepare: func(t *testing.T, s *cmdTestSetup) {
				rec := s.seed(t, "ws-1", "completed", nil)
				s.commitWork(t, rec, 1)
				work := rec.Dir().Work()
				mustGit(t, work, "checkout", "--quiet", "-b", "side", "HEAD~1")
				testutil.WriteFile(t, filepath.Join(work, "side.txt"), "side")
				mustGit(t, work, "add", "side.txt")
				mustGit(t, work, "commit", "--quiet", "-m", "side")
				mustGit(t, work, "checkout", "--quiet", "main")
				mustGit(t, work, "merge", "--quiet", "--no-edit", "side")
			},
			want: []string{
				"patches: the history of ws-1-name has a merge commit: a patch series cannot carry it.\n" +
					"Take the files instead: dwoe collect ws-1-name",
			},
		},
		{
			name: "start_commit_gone",
			prepare: func(t *testing.T, s *cmdTestSetup) {
				rec := s.seed(t, "ws-1", "completed", nil)
				s.commitWork(t, rec, 0)
				mustGit(t, rec.Dir().Work(), "commit", "--quiet", "--amend", "--allow-empty", "-m", "rewritten")
			},
			want: []string{
				"patches: the history of ws-1-name no longer contains its start commit\n" +
					"Take the files instead: dwoe collect ws-1-name",
			},
		},
	}
	for _, tt := range tests {
		for _, mbox := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/mbox=%v", tt.name, mbox), func(t *testing.T) {
				t.Parallel()
				setup := newPatchesSetup(t)
				tt.prepare(t, setup)
				dir := filepath.Join(t.TempDir(), "out")
				cmd := &cmdPatches{nameOrID: "ws-1", dir: dir, mbox: mbox}

				err := cmd.Run(setup.env)

				assert.ErrVal(t, err).Contains(tt.want[0]).Fatal()
				for _, part := range tt.want[1:] {
					assert.Contains(t, err.Error(), part)
				}
				assert.NoPathExists(t, dir)
				assert.Eq(t, setup.stdout.String(), "")
			})
		}
	}
}

func TestPatchesCmd_Run_targetExists_isRefusedAndUnchanged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mbox   bool
		target string
	}{
		{"folder", false, "ws-1-name"},
		{"mbox", true, "ws-1-name.mbox"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newPatchesSetup(t)
			setup.commitWork(t, setup.seed(t, "ws-1", "completed", nil), 1)
			dir := t.TempDir()
			target := filepath.Join(dir, tt.target)
			mine := target
			if !tt.mbox {
				mine = filepath.Join(target, "0001-work-on-ws-1-0.txt.patch")
			}
			testutil.WriteFile(t, mine, "mine")

			err := (&cmdPatches{nameOrID: "ws-1", dir: dir, mbox: tt.mbox}).Run(setup.env)

			assert.ErrVal(t, err).Contains(
				"patches: " + target + " exists. Nothing written. Move it away or pass another --dir.").Fatal()
			data, errRead := os.ReadFile(mine)
			assert.ErrVal(t, errRead).Nil().Fatal()
			assert.Eq(t, string(data), "mine")
			entries, errDir := os.ReadDir(dir)
			assert.ErrVal(t, errDir).Nil().Fatal()
			assert.Len(t, entries, 1)
		})
	}
}

func TestPatchesCmd_Run_Batch(t *testing.T) {
	t.Parallel()
	for _, mbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("mbox=%v", mbox), func(t *testing.T) {
			t.Parallel()
			setup := newPatchesSetup(t)
			rec := &batch.Record{ID: "b1"}
			for i := range 3 {
				id := fmt.Sprintf("ws-%d", i)
				setup.commitWork(t, setup.seed(t, id, "completed", nil), i)
				rec.Entries = append(rec.Entries, batch.Entry{TaskFile: "task-" + id + ".yaml", WorkspaceID: id})
			}
			assert.ErrVal(t, batch.SaveRecord(setup.env.DataDir(), rec)).Nil().Fatal()
			dir := t.TempDir()
			cmd := &cmdPatches{batchID: "b1", dir: dir, mbox: mbox}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, setup.stdout.String(), "Patches of batch b1:\n"+
				" ws-0-name  task-ws-0.yaml no commits\n"+
				" ws-1-name  task-ws-1.yaml 1 patch(es)\n"+
				" ws-2-name  task-ws-2.yaml 2 patch(es)\n"+
				"\n"+
				"Wrote 2 of 3 into "+dir+"\n"+
				"Only commits are exported. For files that were not committed: dwoe collect --batch b1\n")
			for i := range 3 {
				name := fmt.Sprintf("ws-%d-name", i)
				switch {
				case i == 0:
					assert.NoPathExists(t, filepath.Join(dir, name))
					assert.NoPathExists(t, filepath.Join(dir, name+".mbox"))
				case mbox:
					assert.PathExists(t, filepath.Join(dir, name+".mbox"))
				default:
					assert.Eq(t, testutil.DirCount(filepath.Join(dir, name), "*.patch"), i)
				}
			}
		})
	}
}

func TestPatchesCmd_Run_Batch_someFail_othersAreWritten(t *testing.T) {
	t.Parallel()
	setup := newPatchesSetup(t)
	setup.commitWork(t, setup.seed(t, "ws-ok", "completed", nil), 1)
	setup.commitWork(t, setup.seed(t, "ws-live", run.StatusRunning, nil), 1)
	setup.commitWork(t, setup.seed(t, "ws-there", "completed", nil), 1)
	dir := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dir, "ws-there-name", "mine.txt"), "mine")
	rec := &batch.Record{ID: "b1", Entries: []batch.Entry{
		{TaskFile: "task-ok.yaml", WorkspaceID: "ws-ok"},
		{TaskFile: "task-live.yaml", WorkspaceID: "ws-live"},
		{TaskFile: "task-there.yaml", WorkspaceID: "ws-there"},
		{TaskFile: "task-x.yaml"},
	}}
	assert.ErrVal(t, batch.SaveRecord(setup.env.DataDir(), rec)).Nil().Fatal()

	err := (&cmdPatches{batchID: "b1", dir: dir}).Run(setup.env)

	assert.ErrVal(t, err).Contains("patches: 3 of 4 run(s) were not written").Fatal()
	out := setup.stdout.String()
	assert.ContainsAll(t, out,
		" ws-ok-name      task-ok.yaml    1 patch(es)\n",
		" ws-live-name    task-live.yaml  failed: workspace ws-live-name is still running: "+
			"wait for it, or run dwoe stop ws-live-name\n",
		" ws-there-name   task-there.yaml failed: "+filepath.Join(dir, "ws-there-name")+" exists.",
		" (no workspace)  task-x.yaml     not started\n",
		"Wrote 1 of 4 into "+dir+"\n",
	)
	assert.False(t, strings.Contains(out, "Take the files instead"))
	assert.Eq(t, testutil.DirCount(filepath.Join(dir, "ws-ok-name"), "*.patch"), 1)
	assert.NoPathExists(t, filepath.Join(dir, "ws-live-name"))
	assert.Eq(t, testutil.DirCount(filepath.Join(dir, "ws-there-name"), "*"), 1)
}
