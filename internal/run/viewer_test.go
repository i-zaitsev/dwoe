// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestViewer_Get(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "test-id", run.StatusStopped)
	testutil.WriteFile(t, filepath.Join(rec.BasePath, "config.yaml"), "description: test task")

	t.Run("found_by_id", func(t *testing.T) {
		r, err := f.viewer.Get("test-id")
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, r.Status, run.StatusStopped)
		assert.Eq(t, r.Task.Description, "test task")
	})

	t.Run("not_found_by_id", func(t *testing.T) {
		_, err := f.viewer.Get("nonexistent")
		assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
	})
}

func TestViewer_reads_observeExitFile_withoutWriting(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		code       int
		wantStatus string
		wantExit   string
	}{
		{"success", 0, run.StatusCompleted, "success"},
		{"failure", 2, run.StatusFailed, "exit code 2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			rec := f.seed(t, "ws-1", run.StatusRunning)
			writeExit(t, rec, tt.code)
			writeLog(t, rec, "line\n")
			before := stateFile(t, f)

			got, err := f.viewer.Get("ws-1")
			assert.ErrVal(t, err).Nil().Fatal()
			list, err := f.viewer.List()
			assert.ErrVal(t, err).Nil().Fatal()
			logs, err := f.viewer.Logs(context.Background(), "ws-1", true)
			assert.ErrVal(t, err).Nil().Fatal()

			assert.Eq(t, got.Status, tt.wantStatus)
			assert.Eq(t, got.ExitStatus(), tt.wantExit)
			assert.NotNil(t, got.FinishedAt)
			assert.Eq(t, list[0].Status, tt.wantStatus)
			assert.Eq(t, readAll(t, logs), "line\n")
			assert.Eq(t, stateFile(t, f), before)
			assert.Eq(t, f.stored(t, "ws-1").Status, run.StatusRunning)
		})
	}
}

func TestViewer_GetByName(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "some-id", run.StatusPending, named("my-task"))

	t.Run("found_by_name", func(t *testing.T) {
		r, err := f.viewer.GetByName("my-task")
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, r.ID, "some-id")
	})

	t.Run("not_found_by_name", func(t *testing.T) {
		_, err := f.viewer.GetByName("nonexistent")
		assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
	})
}

func TestViewer_GetByName_sameName_prefersRunningThenNewest(t *testing.T) {
	t.Parallel()

	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newer := older.Add(time.Hour)
	tests := []struct {
		name        string
		olderStatus string
		newerStatus string
		wantID      string
	}{
		{"none_running_newest_wins", run.StatusCompleted, run.StatusFailed, "newer"},
		{"older_running_wins", run.StatusRunning, run.StatusCompleted, "older"},
		{"both_running_newest_wins", run.StatusRunning, run.StatusRunning, "newer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.seed(t, "older", tt.olderStatus, named("job"), createdAt(older))
			f.seed(t, "newer", tt.newerStatus, named("job"), createdAt(newer))
			for i := range 8 {
				f.seed(t, fmt.Sprintf("other-%d", i), run.StatusCompleted)
			}

			r, err := f.viewer.GetByName("job")

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, r.ID, tt.wantID)
		})
	}
}

func TestViewer_Resolve(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "abc-111-full-id", run.StatusRunning, named("ws-one"))
	f.seed(t, "abc-222-full-id", run.StatusRunning, named("ws-two"))
	f.seed(t, "xyz-333-full-id", run.StatusRunning, named("ws-three"))

	tests := []struct {
		name   string
		ref    string
		wantID string
	}{
		{"exact_id", "abc-111-full-id", "abc-111-full-id"},
		{"name", "ws-two", "abc-222-full-id"},
		{"unique_prefix", "xyz", "xyz-333-full-id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := f.viewer.Resolve(tt.ref)
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, r.ID, tt.wantID)
		})
	}

	t.Run("ambiguous_prefix", func(t *testing.T) {
		_, err := f.viewer.Resolve("abc")
		assert.ErrVal(t, err).As(new(*run.AmbiguousMatchError)).Fatal()
	})

	t.Run("not_found", func(t *testing.T) {
		_, err := f.viewer.Resolve("zzz")
		assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
	})
}

func TestViewer_Resolve_emptyReference_matchesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "only-id", run.StatusCompleted, named("only"))

	_, err := f.viewer.Resolve("")
	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()

	_, err = f.viewer.ResolvePrefix("")
	assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
}

func TestViewer_List_newestFirst(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	f.seed(t, "old", run.StatusCompleted, createdAt(now.Add(-time.Hour)))
	f.seed(t, "new", run.StatusCompleted, createdAt(now))
	f.seed(t, "undated", run.StatusCompleted)

	list, err := f.viewer.List()

	assert.ErrVal(t, err).Nil().Fatal()
	ids := make([]string, len(list))
	for i, r := range list {
		ids[i] = r.ID
	}
	assert.NoDiff(t, []string{"new", "old", "undated"}, ids)
}

func TestViewer_List_sameTimeAndName_ordersByID(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	want := []string{"id-a", "id-b", "id-c", "id-d", "id-e", "id-f"}
	for _, id := range []string{"id-d", "id-a", "id-f", "id-c", "id-b", "id-e"} {
		f.seed(t, id, run.StatusCompleted, named("job"), createdAt(at))
	}

	for range 5 {
		runs, err := f.viewer.List()
		assert.ErrVal(t, err).Nil().Fatal()
		got := make([]string, len(runs))
		for i, r := range runs {
			got[i] = r.ID
		}
		assert.NoDiff(t, want, got)
	}
}

func TestViewer_List_unreadableConfig_keepsOthers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.seed(t, "good", run.StatusCompleted)
	bad := f.seed(t, "bad", run.StatusCompleted)
	assert.ErrVal(t, os.Remove(filepath.Join(bad.BasePath, "config.yaml"))).Nil().Fatal()

	list, err := f.viewer.List()

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, list, 2)
	for _, r := range list {
		assert.Eq(t, r.Task == nil, r.ID == "bad")
	}
}

func TestViewer_Diff(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "ws-1", run.StatusRunning)
	mustGit(t, "init", rec.Dir().Work(), "--initial-branch", "main")
	commit(t, rec.Dir().Work(), "base.txt", "base", "initial")
	rec.BaseRev = mustGit(t, "-C", rec.Dir().Work(), "rev-parse", "HEAD")
	assert.ErrVal(t, f.store.Save(rec)).Nil().Fatal()
	commit(t, rec.Dir().Work(), "feature.go", "package main", "add feature")

	info, err := f.viewer.Diff("ws-1")

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, info.Commits, 1)
	assert.Eq(t, info.Commits[0].Message, "add feature")
	assert.Contains(t, info.Stat, "feature.go")
	assert.Contains(t, info.Diff, "package main")
}

func TestViewer_Logs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "ws-1", run.StatusCompleted)
	f.seed(t, "ws-2", run.StatusCompleted)
	writeLog(t, rec, "saved output\n")

	t.Run("from_file", func(t *testing.T) {
		rc, err := f.viewer.Logs(context.Background(), "ws-1", false)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, readAll(t, rc), "saved output\n")
	})

	t.Run("follow_closed_run_ends", func(t *testing.T) {
		rc, err := f.viewer.Logs(context.Background(), "ws-1", true)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, readAll(t, rc), "saved output\n")
	})

	t.Run("no_log_file", func(t *testing.T) {
		_, err := f.viewer.Logs(context.Background(), "ws-2", false)
		assert.ErrVal(t, err).NotNil().Fatal()
	})

	t.Run("not_found", func(t *testing.T) {
		_, err := f.viewer.Logs(context.Background(), "nope", false)
		assert.ErrVal(t, err).As(new(*run.NotFoundError)).Fatal()
	})
}

func TestViewer_Logs_follow_endsWhenRunCloses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "ws-1", run.StatusRunning)

	rc, err := f.viewer.Logs(context.Background(), "ws-1", true)
	assert.ErrVal(t, err).Nil().Fatal()
	got := make(chan string)
	go func() {
		data, _ := io.ReadAll(rc)
		got <- string(data)
	}()

	logPath := filepath.Join(rec.Dir().Logs(), sandbox.LogFile)
	out, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	assert.ErrVal(t, err).Nil().Fatal()
	for _, line := range []string{"one\n", "two\n"} {
		_, err = out.WriteString(line)
		assert.ErrVal(t, err).Nil().Fatal()
		time.Sleep(20 * time.Millisecond)
	}
	assert.ErrVal(t, out.Close()).Nil().Fatal()
	writeExit(t, rec, 0)

	select {
	case logs := <-got:
		assert.Eq(t, logs, "one\ntwo\n")
	case <-time.After(5 * time.Second):
		t.Fatal("follow did not end after the run closed")
	}
}

func TestViewer_Logs_follow_contextDone_ends(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	rec := f.seed(t, "ws-1", run.StatusRunning)
	writeLog(t, rec, "one\n")
	ctx, cancel := context.WithCancel(context.Background())

	rc, err := f.viewer.Logs(ctx, "ws-1", true)
	assert.ErrVal(t, err).Nil().Fatal()
	buf := make([]byte, 16)
	n, err := rc.Read(buf)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, string(buf[:n]), "one\n")

	cancel()
	_, err = rc.Read(buf)
	assert.ErrVal(t, err).Is(context.Canceled).Fatal()
	assert.ErrVal(t, rc.Close()).Nil().Fatal()
}

func TestViewer_BatchRecords_missingDir_isEmpty(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	records, err := f.viewer.BatchRecords()

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, records, 0)
}
