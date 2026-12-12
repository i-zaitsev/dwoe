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

func TestStatusCmd_Parse(t *testing.T) {
	t.Parallel()
	cmd := new(cmdStatus)
	assert.ErrVal(t, cmd.Parse([]string{"ws-1"})).Nil().Fatal()
	assert.Eq(t, cmd.nameOrID, "ws-1")
}

func TestStatusCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdStatus) })
}

func TestStatusCmd_Run(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	now := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	setup.seed(t, "ws-1", "running", &now)
	cmd := &cmdStatus{nameOrID: "ws-1"}

	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(),
		"Name:     ws-1 name",
		"ID:       ws-1",
		"Status:   running",
		"Created:  2001-01-01 00:00:00",
	)
}

func TestStatusCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	cmd := &cmdStatus{nameOrID: "no-such-ws"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}
