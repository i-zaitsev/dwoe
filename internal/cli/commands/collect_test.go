// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"fmt"
	"path/filepath"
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
		{"name_only", []string{"ws-1"}, cmdCollect{nameOrID: "ws-1", dir: "patches"}},
		{"dir", []string{"--dir", "/tmp/out", "my-ws"}, cmdCollect{nameOrID: "my-ws", dir: "/tmp/out"}},
		{"mbox", []string{"--mbox", "ws-1"}, cmdCollect{nameOrID: "ws-1", dir: "patches", mbox: true}},
		{"batch", []string{"--batch", "abc-123"}, cmdCollect{batchID: "abc-123", dir: "patches"}},
		{
			"batch_dir_mbox",
			[]string{"--batch", "abc-123", "--dir", "out", "--mbox"},
			cmdCollect{batchID: "abc-123", dir: "out", mbox: true},
		},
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

func TestCollectCmd_Parse_removedFlags_areRejected(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"--repo", "/tmp/repo", "ws-1"},
		{"--branch", "feat/x", "ws-1"},
	} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			err := new(cmdCollect).Parse(args)
			assert.ErrVal(t, err).Contains("flag provided but not defined").Fatal()
		})
	}
}

func TestCollectCmd_Run_Single(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		mbox      bool
		wantApply string
		wantFiles string
		wantCount int
	}{
		{"patch_files", false, "ws-1 name/*.patch", filepath.Join("ws-1 name", "*.patch"), 3},
		{"mbox", true, "ws-1 name.mbox", "ws-1 name.mbox", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			setup.commitWork(t, setup.seed(t, "ws-1", "completed", nil), 3)
			dir := t.TempDir()
			cmd := &cmdCollect{nameOrID: "ws-1", dir: dir, mbox: tt.mbox}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.ContainsAll(t, setup.stdout.String(),
				"Collected 3 patch(es) from ws-1 name",
				"Apply with: git am "+filepath.Join(dir, tt.wantApply),
			)
			assert.Eq(t, testutil.DirCount(dir, tt.wantFiles), tt.wantCount)

			target := gitRepo(t)
			files, errGlob := filepath.Glob(filepath.Join(dir, tt.wantFiles))
			assert.ErrVal(t, errGlob).Nil().Fatal()
			mustGit(t, target, append([]string{"am"}, files...)...)
			assert.Eq(t, mustGit(t, target, "rev-list", "--count", "HEAD"), "4")
		})
	}
}

func TestCollectCmd_Run_noCommits_writesNothing(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.commitWork(t, setup.seed(t, "ws-1", "completed", nil), 0)
	dir := filepath.Join(t.TempDir(), "out")
	cmd := &cmdCollect{nameOrID: "ws-1", dir: dir}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Contains(t, setup.stdout.String(), "No commits to collect from workspace ws-1 name.")
	assert.NoPathExists(t, dir)
}

func TestCollectCmd_Run_Batch(t *testing.T) {
	t.Parallel()

	for _, mbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("mbox=%v", mbox), func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			rec := &batch.Record{ID: "b1"}
			for i := range 4 {
				id := fmt.Sprintf("ws-%d", i)
				setup.commitWork(t, setup.seed(t, id, "completed", nil), i+1)
				entry := batch.Entry{WorkspaceID: id, Series: "task-" + id}
				if i == 0 {
					entry = batch.Entry{WorkspaceID: id, Branch: "task-" + id}
				}
				rec.Entries = append(rec.Entries, entry)
			}
			assert.ErrVal(t, batch.SaveRecord(setup.env.DataDir(), rec)).Nil().Fatal()
			dir := t.TempDir()
			cmd := &cmdCollect{batchID: "b1", dir: dir, mbox: mbox}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Contains(t, setup.stdout.String(), "Collected 4/4 workspaces into "+dir)
			for i := range 4 {
				series := fmt.Sprintf("task-ws-%d", i)
				if mbox {
					assert.PathExists(t, filepath.Join(dir, series+".mbox"))
					continue
				}
				assert.Eq(t, testutil.DirCount(filepath.Join(dir, series), "*.patch"), i+1)
			}
		})
	}
}

func TestCollectCmd_Run_Batch_oneFails_reportsIt(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.commitWork(t, setup.seed(t, "ws-ok", "completed", nil), 1)
	setup.seedRunning(t, "ws-live", nil)
	rec := &batch.Record{ID: "b1", Entries: []batch.Entry{
		{WorkspaceID: "ws-ok", Series: "task-ok"},
		{WorkspaceID: "ws-live", Series: "task-live"},
	}}
	assert.ErrVal(t, batch.SaveRecord(setup.env.DataDir(), rec)).Nil().Fatal()
	dir := t.TempDir()
	cmd := &cmdCollect{batchID: "b1", dir: dir}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Contains("1 workspace(s) failed").Fatal()
	assert.ContainsAll(t, setup.stdout.String(), "task-live", "skipped", "Collected 1/2 workspaces")
	assert.Eq(t, testutil.DirCount(filepath.Join(dir, "task-ok"), "*.patch"), 1)
}

func TestCollectCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	cmd := &cmdCollect{nameOrID: "no-such", dir: t.TempDir()}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}

func TestCollectCmd_Run_notClosed_isDeclined(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"running", "pending"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			if status == "running" {
				setup.seedRunning(t, "ws-1", nil)
			} else {
				setup.seed(t, "ws-1", status, nil)
			}
			dir := filepath.Join(t.TempDir(), "out")
			cmd := &cmdCollect{nameOrID: "ws-1", dir: dir}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Contains("is still " + status).Fatal()
			assert.NoPathExists(t, dir)
		})
	}
}
