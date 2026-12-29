// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/pkg/assert"
)

func TestInspectCmd_Parse(t *testing.T) {
	t.Parallel()
	cmd := new(cmdInspect)
	assert.ErrVal(t, cmd.Parse([]string{"ws-1"})).Nil().Fatal()
	assert.Eq(t, cmd.nameOrID, "ws-1")
}

func TestInspectCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdInspect) })
}

func TestInspectCmd_Run(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	now := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	rec := setup.seedRunning(t, "ws-1", &now)
	rec.StartedAt = &now
	rec.Runtime = "host"
	setup.save(t, rec)
	cmd := &cmdInspect{nameOrID: "ws-1"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(),
		"Name:       ws-1-name",
		"ID:         ws-1",
		"Status:     running",
		"BasePath:",
		"Sandbox:    box-ws-1",
		"Runtime:    host",
		"Created:    2001-01-01 00:00:00",
	)
}

func TestInspectCmd_Run_ParentID(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	now := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	ws := setup.seed(t, "ws-child", "completed", &now)
	ws.ParentID = "parent-xyz"
	setup.save(t, ws)
	cmd := &cmdInspect{nameOrID: "ws-child"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Contains(t, setup.stdout.String(), "Parent:     parent-xyz")
}

func TestInspectCmd_Run_NoSandbox(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	now := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	setup.seed(t, "ws-cleanup", "completed", &now)
	cmd := &cmdInspect{nameOrID: "ws-cleanup"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(), "Sandbox:    (none)", "Runtime:    (none)")
}

func TestInspectCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	cmd := &cmdInspect{nameOrID: "no-such-ws"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}

func TestInspectCmd_Run_AmbiguousPrefix(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	now := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	setup.seed(t, "abc-111", "running", &now)
	setup.seed(t, "abc-222", "stopped", &now)
	cmd := &cmdInspect{nameOrID: "abc"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.AmbiguousMatchError)).Fatal()
}

func TestInspectCmd_Run_UniquePrefix(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	now := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	setup.seed(t, "abc-111", "running", &now)
	setup.seed(t, "xyz-999", "stopped", &now)
	cmd := &cmdInspect{nameOrID: "abc"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(),
		"ID:         abc-111",
		"Status:     running",
	)
}
