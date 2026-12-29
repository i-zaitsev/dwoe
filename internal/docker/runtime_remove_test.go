// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestRuntime_Remove_logDump(t *testing.T) {
	const output = "[00:00:00] Starting workspace\nhello from the agent\n"

	tests := []struct {
		name    string
		prepare func(t *testing.T, logDir, victim string)
		wantLog string
	}{
		{
			name:    "no_log_file_is_dumped",
			prepare: func(t *testing.T, logDir, victim string) {},
			wantLog: output,
		},
		{
			name: "log_written_by_the_sandbox_is_kept",
			prepare: func(t *testing.T, logDir, victim string) {
				t.Helper()
				path := filepath.Join(logDir, sandbox.LogFile)
				assert.ErrVal(t, os.WriteFile(path, []byte("own log\n"), 0o644)).Nil().Fatal()
			},
			wantLog: "own log\n",
		},
		{
			name: "dangling_link_is_not_followed",
			prepare: func(t *testing.T, logDir, victim string) {
				t.Helper()
				rel, err := filepath.Rel(logDir, victim)
				assert.ErrVal(t, err).Nil().Fatal()
				assert.ErrVal(t, os.Symlink(rel, filepath.Join(logDir, sandbox.LogFile))).Nil().Fatal()
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			logDir := filepath.Join(home, ".dwoe", "workspaces", "id1", "logs", "agent")
			assert.ErrVal(t, os.MkdirAll(logDir, 0o755)).Nil().Fatal()
			victim := filepath.Join(home, ".zshenv")
			tt.prepare(t, logDir, victim)

			rt := fakeDockerRuntime(t, logDir, output)
			err := rt.Remove(context.Background(), "box")

			assert.ErrVal(t, err).Nil().Fatal()
			assert.NoPathExists(t, victim)
			if tt.wantLog != "" {
				assert.Eq(t, testutil.ReadFile(t, filepath.Join(logDir, sandbox.LogFile)), tt.wantLog)
				return
			}
			info, errLink := os.Lstat(filepath.Join(logDir, sandbox.LogFile))
			assert.ErrVal(t, errLink).Nil().Fatal()
			assert.True(t, info.Mode()&os.ModeSymlink != 0)
		})
	}
}

// fakeDockerRuntime returns a runtime connected to a fake Docker API, which
// reports the agent container of the sandbox "box" as exited, with logDir
// mounted at /logs and output as its logs.
func fakeDockerRuntime(t *testing.T, logDir, output string) *Runtime {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/_ping"):
			w.Header().Set("Api-Version", "1.52")
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("OK"))
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/containers/dwoe-box-agent/json"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":    "abc",
				"Name":  "/dwoe-box-agent",
				"Image": "img",
				"State": map[string]any{"Status": "exited", "ExitCode": 0},
				"Mounts": []map[string]any{
					{"Type": "bind", "Source": logDir, "Destination": "/logs", "RW": true},
				},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(p, "/containers/dwoe-box-agent/logs"):
			w.Header().Set("Content-Type", "application/vnd.docker.multiplexed-stream")
			hdr := make([]byte, 8)
			hdr[0] = 1
			binary.BigEndian.PutUint32(hdr[4:], uint32(len(output)))
			_, _ = w.Write(hdr)
			_, _ = w.Write([]byte(output))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, `{"message":"no such thing"}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv("DOCKER_API_VERSION", "1.52")
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	cli, err := NewClient()
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = cli.Close() })
	return NewRuntime(cli)
}
