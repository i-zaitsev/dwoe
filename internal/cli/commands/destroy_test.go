// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"testing"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/pkg/assert"
	"github.com/i-zaitsev/pkg/cmd"
)

func TestDestroyCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		args      []string
		wantID    string
		wantForce bool
		wantAll   bool
	}{
		{name: "positional", args: []string{"ws-1"}, wantID: "ws-1"},
		{name: "force_short", args: []string{"-f", "ws-1"}, wantID: "ws-1", wantForce: true},
		{name: "all_force", args: []string{"--all", "--force"}, wantForce: true, wantAll: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdDestroy)
			assert.ErrVal(t, cmd.Parse(tc.args)).Nil().Fatal()
			assert.Eq(t, cmd.nameOrID, tc.wantID)
			assert.Eq(t, cmd.force, tc.wantForce)
			assert.Eq(t, cmd.all, tc.wantAll)
		})
	}
}

func TestDestroyCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdDestroy) })
}

func TestDestroyCmd_Run_Stopped(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.seed(t, "ws-1", "stopped", nil)
	cmd := &cmdDestroy{nameOrID: "ws-1"}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(), "Destroying workspace:", "Workspace destroyed.")
	_, err := setup.store.Load("ws-1")
	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}

func TestDestroyCmd_Run_RunningRequiresForce(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.seedRunning(t, "ws-1", nil)
	cmd := &cmdDestroy{nameOrID: "ws-1"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Is(errWsRunning).Fatal()
}

func TestDestroyCmd_Run_RunningWithForce(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.seedRunning(t, "ws-1", nil)
	cmd := &cmdDestroy{nameOrID: "ws-1", force: true}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	_, err := setup.store.Load("ws-1")
	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}

func TestDestroyCmd_Run_All(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.seed(t, "ws-1", "stopped", nil)
	setup.seedRunning(t, "ws-2", nil)
	cmd := &cmdDestroy{all: true, force: true}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	assert.Zero(t, setup.count(t))
}

func TestDestroyCmd_Run_AllWithoutForce(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	c := &cmdDestroy{all: true}

	err := c.Run(setup.env)

	assert.ErrVal(t, err).As(new(*cmd.ErrArgMissing)).Fatal()
}

func TestDestroyCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	cmd := &cmdDestroy{nameOrID: "no-such-ws"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}
