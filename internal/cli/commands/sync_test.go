// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"testing"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/pkg/assert"
)

func TestSyncCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		args   []string
		wantID string
	}{
		{name: "all", args: nil},
		{name: "one", args: []string{"ws-1"}, wantID: "ws-1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdSync)
			assert.ErrVal(t, cmd.Parse(tc.args)).Nil().Fatal()
			assert.Eq(t, cmd.nameOrID, tc.wantID)
		})
	}
}

func TestSyncCmd_Parse_UnknownFlag(t *testing.T) {
	t.Parallel()
	err := new(cmdSync).Parse([]string{"-badflag"})
	assert.ErrVal(t, err).Contains("flag provided but not defined").Fatal()
}

func TestSyncCmd_Run_All(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	writeExit(t, setup.seed(t, "finished", run.StatusRunning, nil), 0)
	writeExit(t, setup.seed(t, "broken", run.StatusRunning, nil), 2)
	setup.seed(t, "lost", run.StatusRunning, nil)
	setup.seedRunning(t, "live", nil)
	setup.seed(t, "idle", run.StatusStopped, nil)
	cmd := new(cmdSync)

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()

	assert.Eq(t, setup.stdout.String(), ""+
		"Synced 4 workspace(s):\n"+
		"  broken name              failed\n"+
		"  finished name            completed\n"+
		"  live name                running\n"+
		"  lost name                failed\n")
	assert.Eq(t, setup.stored(t, "finished").Status, run.StatusCompleted)
	assert.Eq(t, setup.stored(t, "broken").Status, run.StatusFailed)
	assert.Eq(t, setup.stored(t, "lost").Status, run.StatusFailed)
	assert.Eq(t, setup.stored(t, "live").Status, run.StatusRunning)
	assert.Eq(t, setup.stored(t, "idle").Status, run.StatusStopped)
}

func TestSyncCmd_Run_NothingRunning(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.seed(t, "idle", run.StatusCompleted, nil)
	cmd := new(cmdSync)

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()

	assert.Eq(t, setup.stdout.String(), "No running workspaces.\n")
}

func TestSyncCmd_Run_One(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	writeExit(t, setup.seed(t, "ws-1", run.StatusRunning, nil), 0)
	writeExit(t, setup.seed(t, "ws-2", run.StatusRunning, nil), 0)
	cmd := &cmdSync{nameOrID: "ws-1"}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()

	assert.Eq(t, setup.stdout.String(), "Workspace ws-1 name: completed\n")
	assert.Eq(t, setup.stored(t, "ws-1").Status, run.StatusCompleted)
	assert.Eq(t, setup.stored(t, "ws-2").Status, run.StatusRunning)
}

func TestSyncCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	cmd := &cmdSync{nameOrID: "no-such-ws"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}
