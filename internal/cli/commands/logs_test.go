// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/pkg/assert"
)

func TestLogsCmd_Parse(t *testing.T) {
	t.Parallel()
	cmd := new(cmdLogs)
	assert.ErrVal(t, cmd.Parse([]string{"-f", "ws-test"})).Nil().Fatal()
	assert.Eq(t, cmd.nameOrID, "ws-test")
	assert.Eq(t, cmd.follow, true)
}

func TestLogsCmd_Parse_Errors(t *testing.T) {
	t.Parallel()
	checkParseFails(t, func() cli.Command { return new(cmdLogs) })
}

func TestLogsCmd_Run_Follow(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	rec := setup.seed(t, "ws-test", "running", nil)
	writeLog(t, rec, "line1\nline2\n")

	go func() {
		logPath := filepath.Join(rec.Dir().Logs(), sandbox.LogFile)
		f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return
		}
		_, _ = f.WriteString("line3\n")
		_ = f.Close()
		_ = os.WriteFile(filepath.Join(rec.Dir().Logs(), sandbox.ExitFile), []byte("0\n"), 0o644)
	}()

	cmd := &cmdLogs{nameOrID: "ws-test", follow: true}
	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	assert.Eq(t, setup.stdout.String(), "line1\nline2\nline3\n")
}

func TestLogsCmd_Run_SentinelInContent(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	rec := setup.seed(t, "ws-test", "completed", nil)
	writeLog(t, rec, ""+
		`before`+"\n"+
		`{"content":"Write exactly <promise>DONE</promise> as your final output"}`+"\n"+
		`after`+"\n")

	cmd := &cmdLogs{nameOrID: "ws-test", follow: true}
	assert.ErrVal(t, cmd.Run(setup.env)).Nil().Fatal()
	assert.Eq(t, setup.stdout.String(),
		"before\n"+
			"{\"content\":\"Write exactly <promise>DONE</promise> as your final output\"}\n"+
			"after\n")
}

func TestLogsCmd_Run_NoLogFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status  string
		wantErr string
	}{
		{"completed", "logs unavailable"},
		{"failed", "logs unavailable"},
		{"pending", "no such file"},
	}
	for _, tc := range tests {
		t.Run(tc.status, func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			setup.seed(t, "ws-test", tc.status, nil)
			cmd := &cmdLogs{nameOrID: "ws-test"}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Contains(tc.wantErr).Fatal()
		})
	}
}

func TestLogsCmd_Run_NotFound(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	cmd := &cmdLogs{nameOrID: "no-such-ws", follow: true}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}
