// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestStatusOf(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status string
		code   int
		want   sandbox.Status
	}{
		{"running", 0, sandbox.Status{Running: true}},
		{"created", 0, sandbox.Status{}},
		{"paused", 0, sandbox.Status{Running: true}},
		{"restarting", 0, sandbox.Status{Running: true}},
		{"exited", 0, sandbox.Status{}},
		{"exited", 3, sandbox.Status{ExitCode: 3}},
		{"dead", 137, sandbox.Status{ExitCode: 137}},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			t.Parallel()
			got := statusOf(ContainerInfo{Status: tt.status, ExitCode: tt.code})
			assert.NoDiff(t, tt.want, got)
		})
	}
}

func TestWrap(t *testing.T) {
	t.Parallel()

	t.Run("not_found", func(t *testing.T) {
		t.Parallel()
		err := wrap("job", errMissing)
		assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Contains("job").Fatal()
	})

	t.Run("daemon_error", func(t *testing.T) {
		t.Parallel()
		err := wrap("job", errBoom)
		assert.ErrVal(t, err).Is(errBoom).Contains("job").Fatal()
		assert.False(t, errors.Is(err, sandbox.ErrNotFound))
	})
}

func TestStartable(t *testing.T) {
	t.Parallel()

	gone := wrap("job", errMissing)
	down := wrap("job", errBoom)

	tests := []struct {
		name    string
		status  sandbox.Status
		err     error
		wantErr error
	}{
		{name: "nothing_there", err: gone},
		{name: "leftover_exited", status: sandbox.Status{ExitCode: 1}},
		{name: "running", status: sandbox.Status{Running: true}, wantErr: sandbox.ErrExists},
		{name: "daemon_error", err: down, wantErr: errBoom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := startable("job", tt.status, tt.err)

			if tt.wantErr == nil {
				assert.ErrVal(t, err).Nil().Fatal()
				return
			}
			assert.ErrVal(t, err).Is(tt.wantErr).Fatal()
		})
	}
}

func TestLogDumpPath(t *testing.T) {
	t.Parallel()

	mounts := []Mount{
		{Source: "/data/ws/workspace", Target: "/workspace"},
		{Source: "/data/ws/logs/agent", Target: "/logs"},
	}
	const logPath = "/data/ws/logs/agent/container.log"

	tests := []struct {
		name     string
		mounts   []Mount
		existing string
		wantPath string
		wantOK   bool
	}{
		{"missing_log_is_dumped", mounts, "", logPath, true},
		{"log_written_by_the_sandbox_is_kept", mounts, logPath, "", false},
		{"no_log_mount", mounts[:1], "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			exists := func(path string) bool { return path == tt.existing }

			path, ok := logDumpPath(tt.mounts, exists)

			assert.Eq(t, ok, tt.wantOK)
			assert.Eq(t, path, tt.wantPath)
		})
	}
}

func TestPlan_write(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	p, err := newPlan(sandbox.Spec{
		Name:    "job",
		Scratch: dir,
		Files:   []sandbox.File{{Path: "/home/agent/.claude/settings.json", Content: []byte("{}")}},
		Network: sandbox.Network{Allow: []string{"example.com"}, ProxyPort: 3128},
	})
	assert.ErrVal(t, err).Nil().Fatal()

	assert.ErrVal(t, p.write()).Nil().Fatal()

	assert.Contains(t, testutil.ReadFile(t, filepath.Join(dir, "proxy", "squid.conf")), "http_port 3128")
	assert.Contains(t, testutil.ReadFile(t, filepath.Join(dir, "proxy", "allowlist.txt")), "example.com")
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(dir, "files", "home", "agent", ".claude", "settings.json")), "{}")
	assert.PathExists(t, filepath.Join(dir, "logs", "proxy"))
}

func TestRuntime_Name(t *testing.T) {
	t.Parallel()
	assert.Eq(t, NewRuntime(nil).Name(), "docker")
}
