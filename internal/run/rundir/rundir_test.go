// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rundir

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestMain(m *testing.M) {
	provider.RegisterDefaultProviders()
	os.Exit(m.Run())
}

func newDir(t *testing.T) Dir {
	t.Helper()
	d := Dir(filepath.Join(t.TempDir(), "run"))
	assert.ErrVal(t, d.Init()).Nil().Fatal()
	return d
}

func TestDir_paths(t *testing.T) {
	t.Parallel()

	d := Dir("/data/workspaces/id")

	assert.Eq(t, d.Work(), "/data/workspaces/id/workspace")
	assert.Eq(t, d.Logs(), "/data/workspaces/id/logs/agent")
	assert.Eq(t, d.DoneFile(), "/data/workspaces/id/.dwoe-done")
}

func TestDir_InitAndRemove(t *testing.T) {
	t.Parallel()

	d := newDir(t)

	for _, sub := range []string{"workspace", "logs/agent", "logs/proxy", ".docker"} {
		assert.PathExists(t, filepath.Join(string(d), sub))
	}
	assert.ErrVal(t, d.Remove()).Nil().Fatal()
	assert.NoPathExists(t, string(d))
	assert.ErrVal(t, d.Remove()).Nil().Fatal()
}

func TestDir_task(t *testing.T) {
	t.Parallel()

	t.Run("round_trip", func(t *testing.T) {
		t.Parallel()
		d := newDir(t)
		cfg := task.NewFrom(&task.Config{
			Name:        "job",
			Description: "a test task",
			Source:      task.Source{LocalPath: "/source"},
		}, task.NewGlobal())

		assert.ErrVal(t, d.SaveTask(cfg)).Nil().Fatal()
		got, err := d.LoadTask()

		assert.ErrVal(t, err).Nil().Fatal()
		assert.NoDiff(t, cfg, got)
	})

	t.Run("fills_defaults", func(t *testing.T) {
		t.Parallel()
		d := newDir(t)
		testutil.WriteFile(t, filepath.Join(string(d), "config.yaml"), "description: bare\n")

		got, err := d.LoadTask()

		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, got.Description, "bare")
		assert.NotNil(t, got.Agent)
		assert.NotNil(t, got.Resources)
	})

	t.Run("missing", func(t *testing.T) {
		t.Parallel()
		_, err := newDir(t).LoadTask()
		assert.ErrVal(t, err).Is(os.ErrNotExist).Fatal()
	})

	t.Run("malformed", func(t *testing.T) {
		t.Parallel()
		d := newDir(t)
		testutil.WriteFile(t, filepath.Join(string(d), "config.yaml"), "name: [unclosed\n")
		_, err := d.LoadTask()
		assert.ErrVal(t, err).NotNil().Fatal()
	})
}

func TestDir_Exit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		content  *string
		wantCode int
		wantNil  bool
	}{
		{name: "missing", wantNil: true},
		{name: "zero", content: ptr("0\n"), wantCode: 0},
		{name: "nonzero_no_newline", content: ptr("2"), wantCode: 2},
		{name: "garbage", content: ptr("oops\n"), wantNil: true},
		{name: "empty", content: ptr(""), wantNil: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newDir(t)
			path := filepath.Join(d.Logs(), sandbox.ExitFile)
			if tt.content != nil {
				testutil.WriteFile(t, path, *tt.content)
			}

			exit := d.Exit()

			if tt.wantNil {
				assert.Nil(t, exit)
				return
			}
			info, err := os.Stat(path)
			assert.ErrVal(t, err).Nil().Fatal()
			assert.NoDiff(t, &Exit{Code: tt.wantCode, At: info.ModTime()}, exit)
		})
	}
}

func TestDir_ClearExit(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	testutil.WriteFile(t, filepath.Join(d.Logs(), sandbox.ExitFile), "1\n")

	assert.ErrVal(t, d.ClearExit()).Nil().Fatal()
	assert.Nil(t, d.Exit())
	assert.ErrVal(t, d.ClearExit()).Nil().Fatal()
}

func TestDir_OpenLog(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	_, err := d.OpenLog()
	assert.ErrVal(t, err).Is(os.ErrNotExist).Fatal()

	testutil.WriteFile(t, filepath.Join(d.Logs(), sandbox.LogFile), "saved output\n")
	rc, err := d.OpenLog()
	assert.ErrVal(t, err).Nil().Fatal()
	data, err := io.ReadAll(rc)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, rc.Close()).Nil().Fatal()
	assert.Eq(t, string(data), "saved output\n")
}

func appendLog(t *testing.T, d Dir, content string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(d.Logs(), sandbox.LogFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	assert.ErrVal(t, err).Nil().Fatal()
	_, err = f.WriteString(content)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, f.Close()).Nil().Fatal()
}

func TestDir_FollowLog_readsUntilClosed(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	closed := make(chan struct{})
	rc := d.FollowLog(context.Background(), func() bool {
		select {
		case <-closed:
			return true
		default:
			return false
		}
	})
	got := make(chan string)
	go func() {
		data, _ := io.ReadAll(rc)
		got <- string(data)
	}()

	time.Sleep(20 * time.Millisecond)
	appendLog(t, d, "one\n")
	time.Sleep(20 * time.Millisecond)
	appendLog(t, d, "two\n")
	close(closed)

	select {
	case logs := <-got:
		assert.Eq(t, logs, "one\ntwo\n")
	case <-time.After(5 * time.Second):
		t.Fatal("follow did not end after the run closed")
	}
	assert.ErrVal(t, rc.Close()).Nil().Fatal()
}

func TestDir_FollowLog_closedRun_drainsAndEnds(t *testing.T) {
	t.Parallel()

	d := newDir(t)
	appendLog(t, d, "saved\n")

	rc := d.FollowLog(context.Background(), func() bool { return true })
	data, err := io.ReadAll(rc)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, string(data), "saved\n")
}

func TestDir_FollowLog_stops(t *testing.T) {
	t.Parallel()

	running := func() bool { return false }

	t.Run("context_done", func(t *testing.T) {
		t.Parallel()
		d := newDir(t)
		appendLog(t, d, "one\n")
		ctx, cancel := context.WithCancel(context.Background())
		rc := d.FollowLog(ctx, running)
		buf := make([]byte, 16)

		n, err := rc.Read(buf)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, string(buf[:n]), "one\n")

		cancel()
		_, err = rc.Read(buf)
		assert.ErrVal(t, err).Is(context.Canceled).Fatal()
	})

	t.Run("close_unblocks_read", func(t *testing.T) {
		t.Parallel()
		d := newDir(t)
		rc := d.FollowLog(context.Background(), running)
		done := make(chan error, 1)
		go func() {
			_, err := rc.Read(make([]byte, 16))
			done <- err
		}()

		time.Sleep(20 * time.Millisecond)
		assert.ErrVal(t, rc.Close()).Nil().Fatal()

		select {
		case err := <-done:
			assert.ErrVal(t, err).Is(os.ErrClosed).Fatal()
		case <-time.After(5 * time.Second):
			t.Fatal("Close did not unblock Read")
		}
		assert.ErrVal(t, rc.Close()).Nil().Fatal()
	})
}

func doneTask() *task.Config {
	return &task.Config{
		Name:           "task-1",
		Description:    "a test task",
		Source:         task.Source{LocalPath: "/source"},
		ContinuePolicy: task.ContinuePolicyResume,
	}
}

func TestDir_Done(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(cfg *task.Config)
		want   bool
	}{
		{"same_task", func(*task.Config) {}, true},
		{"other_name", func(cfg *task.Config) { cfg.Name = "task-2" }, true},
		{"other_policy", func(cfg *task.Config) { cfg.ContinuePolicy = task.ContinuePolicyDefault }, true},
		{
			"other_model",
			func(cfg *task.Config) {
				cfg.Agent = &task.Agent{Provider: provider.Provider{Model: "different-model"}}
			},
			false,
		},
		{"other_prompt_file", func(cfg *task.Config) { cfg.Source.PromptFile = "prompt.md" }, false},
		{"other_description", func(cfg *task.Config) { cfg.Description = "a different task" }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newDir(t)
			assert.ErrVal(t, d.MarkDone(doneTask())).Nil().Fatal()
			asked := doneTask()
			tt.change(asked)

			assert.Eq(t, d.Done(asked), tt.want)
		})
	}
}

func TestDir_Done_withoutMarker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content *string
	}{
		{"missing", nil},
		{"empty", ptr("")},
		{"other_hash", ptr("hash-value")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newDir(t)
			if tt.content != nil {
				testutil.WriteFile(t, d.DoneFile(), *tt.content)
			}

			assert.False(t, d.Done(doneTask()))
		})
	}
}

func TestDir_MarkDone_writesMarker(t *testing.T) {
	t.Parallel()

	d := newDir(t)

	assert.ErrVal(t, d.MarkDone(doneTask())).Nil().Fatal()

	assert.NotEq(t, testutil.ReadFile(t, d.DoneFile()), "")
}

func ptr(s string) *string { return &s }
