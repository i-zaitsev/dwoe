// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/pkg/assert"
)

func TestMain(m *testing.M) {
	provider.RegisterDefaultProviders()
	os.Exit(m.Run())
}

var testNow = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func intPtr(v int) *int { return &v }

func TestRecord_Start(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		from    string
		wantErr bool
	}{
		{"pending", StatusPending, false},
		{"stopped", StatusStopped, false},
		{"running", StatusRunning, true},
		{"completed", StatusCompleted, true},
		{"failed", StatusFailed, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			earlier := testNow.Add(-time.Hour)
			rec := &Record{
				Status:     tt.from,
				ExitCode:   intPtr(1),
				ErrorMsg:   "stopped by user",
				Runtime:    "docker",
				FinishedAt: &earlier,
			}

			err := rec.Start("box", "host", testNow)

			if tt.wantErr {
				assert.ErrVal(t, err).Contains(tt.from).Fatal()
				assert.Eq(t, rec.Status, tt.from)
				assert.Eq(t, rec.Sandbox, "")
				return
			}
			assert.ErrVal(t, err).Nil().Fatal()
			assert.NoDiff(t, &Record{Status: StatusRunning, Sandbox: "box", Runtime: "host", StartedAt: &testNow}, rec)
		})
	}
}

func TestRecord_closingTransitions(t *testing.T) {
	t.Parallel()

	finish := func(code int) func(*Record) bool {
		return func(r *Record) bool { return r.Finish(code, testNow) }
	}
	stop := func(r *Record) bool { return r.Stop(testNow) }
	lose := func(r *Record) bool { return r.Lose(testNow) }

	tests := []struct {
		name       string
		from       string
		apply      func(*Record) bool
		wantOK     bool
		wantStatus string
		wantExit   string
	}{
		{"finish_zero", StatusRunning, finish(0), true, StatusCompleted, "success"},
		{"finish_nonzero", StatusRunning, finish(3), true, StatusFailed, "exit code 3"},
		{"finish_not_running", StatusStopped, finish(0), false, StatusStopped, "pending"},
		{"finish_twice", StatusCompleted, finish(3), false, StatusCompleted, "pending"},
		{"stop", StatusRunning, stop, true, StatusStopped, "stopped by user"},
		{"stop_pending", StatusPending, stop, false, StatusPending, "pending"},
		{"stop_completed", StatusCompleted, stop, false, StatusCompleted, "pending"},
		{"lose", StatusRunning, lose, true, StatusFailed, "sandbox lost"},
		{"lose_not_running", StatusCompleted, lose, false, StatusCompleted, "pending"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &Record{Status: tt.from, Sandbox: "box"}

			ok := tt.apply(rec)

			assert.Eq(t, ok, tt.wantOK)
			assert.Eq(t, rec.Status, tt.wantStatus)
			assert.Eq(t, rec.ExitStatus(), tt.wantExit)
			assert.Eq(t, rec.Sandbox, "box")
			if tt.wantOK {
				assert.NoDiff(t, &testNow, rec.FinishedAt)
			} else {
				assert.Nil(t, rec.FinishedAt)
			}
		})
	}
}

func TestRecord_Reopen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		from   string
		wantOK bool
		want   string
	}{
		{StatusCompleted, true, StatusStopped},
		{StatusFailed, true, StatusStopped},
		{StatusStopped, false, StatusStopped},
		{StatusPending, false, StatusPending},
		{StatusRunning, false, StatusRunning},
	}
	for _, tt := range tests {
		t.Run(tt.from, func(t *testing.T) {
			t.Parallel()
			rec := &Record{Status: tt.from}

			assert.Eq(t, rec.Reopen(), tt.wantOK)
			assert.Eq(t, rec.Status, tt.want)
		})
	}
}

func TestRecord_Closed(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status string
		want   bool
	}{
		{StatusPending, false},
		{StatusRunning, false},
		{StatusStopped, true},
		{StatusCompleted, true},
		{StatusFailed, true},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()
			rec := &Record{Status: tt.status}
			assert.Eq(t, rec.Closed(), tt.want)
		})
	}
}

func TestRecord_dirs(t *testing.T) {
	t.Parallel()

	rec := &Record{BasePath: "/data/workspaces/id"}

	assert.Eq(t, rec.Dir().Work(), "/data/workspaces/id/workspace")
	assert.Eq(t, rec.Dir().Logs(), "/data/workspaces/id/logs/agent")
}

func TestRecord_ExitStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		rec  Record
		want string
	}{
		{"nil exit code", Record{}, "pending"},
		{"nil with error", Record{ErrorMsg: "stopped by user"}, "stopped by user"},
		{"success", Record{ExitCode: intPtr(0)}, "success"},
		{"non-zero", Record{ExitCode: intPtr(1)}, "exit code 1"},
		{"non-zero with message", Record{ExitCode: intPtr(137), ErrorMsg: "exit code 137"}, "exit code 137"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Eq(t, tt.rec.ExitStatus(), tt.want)
		})
	}
}

func TestRecord_RuntimeName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		json string
		want string
	}{
		{"started_with_field", `{"id":"1","status":"completed","runtime":"host","started_at":"2026-12-02T10:00:00Z"}`, "host"},
		{"started_without_field", `{"id":"1","status":"completed","started_at":"2026-12-02T10:00:00Z"}`, "docker"},
		{"never_started", `{"id":"1","status":"pending"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var rec Record
			assert.ErrVal(t, json.Unmarshal([]byte(tt.json), &rec)).Nil().Fatal()
			assert.Eq(t, rec.RuntimeName(), tt.want)
		})
	}
}
