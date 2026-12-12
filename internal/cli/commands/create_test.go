// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"os"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestCreateCmd_Parse(t *testing.T) {
	t.Parallel()
	cmd := new(cmdCreate)
	assert.ErrVal(t, cmd.Parse([]string{"-name", "custom", "/path/to/task.yaml"})).Nil().Fatal()
	assert.Eq(t, cmd.taskPath, "/path/to/task.yaml")
	assert.Eq(t, cmd.name, "custom")
}

func TestCreateCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdCreate) })
}

func TestCreateCmd_Run(t *testing.T) {
	t.Parallel()
	ts := newCmdTestSetup(t)
	cmd := &cmdCreate{taskPath: writeTaskFile(t, t.TempDir(), "test-task")}

	err := cmd.Run(ts.env)

	assert.ErrVal(t, err).Nil().Fatal()
	nDirs := testutil.DirCount(ts.env.DataDir(), "workspaces", "*", "workspace")
	assert.Eq(t, nDirs, 1)
	assert.ContainsAll(t, ts.stdout.String(), "Workspace created: test-task", "Status: pending")
}

func TestCreateCmd_Run_SkipIfDone(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)

	taskFile := createDoneWorkspaceTask(t, setup, t.TempDir())
	cmd := &cmdCreate{taskPath: taskFile}
	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Is(run.ErrWorkspaceDone).Fatal()
	assert.Contains(t, setup.stdout.String(), "Workspace already done")
}

func TestCreateCmd_Run_MissingFile(t *testing.T) {
	t.Parallel()
	ts := newCmdTestSetup(t)
	cmd := &cmdCreate{taskPath: "/no/such/file.yaml"}

	err := cmd.Run(ts.env)

	assert.ErrVal(t, err).Is(os.ErrNotExist).Fatal()
}
