// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/run/rundir"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/pkg/assert"
)

func TestDecide(t *testing.T) {
	t.Parallel()

	errDaemon := errors.New("daemon timeout")
	errGone := fmt.Errorf("inspect: %w", sandbox.ErrNotFound)

	tests := []struct {
		name      string
		status    string
		exit      *rundir.Exit
		box       sandbox.Status
		boxErr    error
		want      action
		wantCode  int
		wantAsked bool
		wantErr   error
	}{
		{name: "pending", status: StatusPending},
		{name: "stopped", status: StatusStopped},
		{name: "completed_with_exit_file", status: StatusCompleted, exit: &rundir.Exit{Code: 1}},
		{name: "exit_file_zero", status: StatusRunning, exit: &rundir.Exit{Code: 0}, want: actFinish},
		{name: "exit_file_nonzero", status: StatusRunning, exit: &rundir.Exit{Code: 2}, want: actFinish, wantCode: 2},
		{
			name: "sandbox_exited", status: StatusRunning,
			box: sandbox.Status{ExitCode: 4}, want: actFinish, wantCode: 4, wantAsked: true,
		},
		{name: "sandbox_gone", status: StatusRunning, boxErr: errGone, want: actLose, wantAsked: true},
		{name: "sandbox_running", status: StatusRunning, box: sandbox.Status{Running: true}, wantAsked: true},
		{name: "sandbox_unknown", status: StatusRunning, boxErr: errDaemon, wantAsked: true, wantErr: errDaemon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			asked := false
			ask := func() (sandbox.Status, error) {
				asked = true
				return tt.box, tt.boxErr
			}

			act, code, err := decide(tt.status, tt.exit, ask)

			assert.Eq(t, act, tt.want)
			assert.Eq(t, code, tt.wantCode)
			assert.Eq(t, asked, tt.wantAsked)
			if tt.wantErr == nil {
				assert.ErrVal(t, err).Nil().Fatal()
			} else {
				assert.ErrVal(t, err).Is(tt.wantErr).Fatal()
			}
		})
	}
}

func TestObserve(t *testing.T) {
	t.Parallel()

	exitAt := testNow.Add(time.Minute)

	tests := []struct {
		name       string
		status     string
		exit       *rundir.Exit
		wantStatus string
		wantExit   string
		wantDone   *time.Time
	}{
		{"running_no_exit", StatusRunning, nil, StatusRunning, "pending", nil},
		{"running_exit_zero", StatusRunning, &rundir.Exit{Code: 0, At: exitAt}, StatusCompleted, "success", &exitAt},
		{"running_exit_nonzero", StatusRunning, &rundir.Exit{Code: 5, At: exitAt}, StatusFailed, "exit code 5", &exitAt},
		{"stopped_keeps_record", StatusStopped, &rundir.Exit{Code: 0, At: exitAt}, StatusStopped, "pending", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := Record{ID: "id", Status: tt.status}

			got := Observe(rec, tt.exit)

			assert.Eq(t, got.Status, tt.wantStatus)
			assert.Eq(t, got.ExitStatus(), tt.wantExit)
			assert.NoDiff(t, tt.wantDone, got.FinishedAt)
			assert.NoDiff(t, Record{ID: "id", Status: tt.status}, rec)
		})
	}
}
