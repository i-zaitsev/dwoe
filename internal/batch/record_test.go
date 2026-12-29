// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package batch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestBatch_SeriesName(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		want, taskFile string
	}{
		{"tasks/agent/boilerplate", "tasks/agent/boilerplate.yaml"},
		{"backlog/refactor/auth-system", "backlog/refactor/auth-system.yaml"},
		{"ad-hoc-job", "ad-hoc-job.yaml"},
		{"01-setup/task", "01-setup/task.yaml"},
		{"02-api/task", "02-api/task.yaml"},
	}
	for _, tc := range testCases {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			got := SeriesName(tc.taskFile)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("SeriesName() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestNewRecord(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 3, 12, 0, 0, 0, time.FixedZone("CET", 3600))

	rec := NewRecord("batch-1", at, "/src", []string{"a/task.yaml", "b.yaml"}, []string{"ws-1", "ws-2"})

	want := &Record{
		ID:        "batch-1",
		SourceDir: "/src",
		CreatedAt: "2026-03-03T11:00:00Z",
		Entries: []Entry{
			{TaskFile: "a/task.yaml", WorkspaceID: "ws-1", Series: "a/task"},
			{TaskFile: "b.yaml", WorkspaceID: "ws-2", Series: "b"},
		},
	}
	if diff := cmp.Diff(want, rec); diff != "" {
		t.Errorf("record mismatch (-want +got):\n%s", diff)
	}
}

func TestBatch_SaveRecord(t *testing.T) {
	t.Parallel()
	rec := &Record{
		ID:        "batch-1",
		SourceDir: "/path/to/source",
		CreatedAt: "2026-03-03T12:00:00Z",
		Entries: []Entry{
			{TaskFile: "task-one.yaml", WorkspaceID: "ws-1", Branch: "agent/one"},
			{TaskFile: "task-two.yaml", WorkspaceID: "ws-2", Branch: "agent/two"},
		},
	}
	dataDir := t.TempDir()
	assert.ErrVal(t, SaveRecord(dataDir, rec)).Nil().Fatal()

	got, err := LoadRecord(dataDir, "batch-1")
	assert.ErrVal(t, err).Nil().Fatal()

	if diff := cmp.Diff(rec, got); diff != "" {
		t.Errorf("round-trip mismatch (-want +got):\n%s", diff)
	}
}

func TestBatch_LoadRecord(t *testing.T) {
	t.Parallel()
	got, err := LoadRecord("testdata", "test-batch")
	assert.ErrVal(t, err).Nil().Fatal()

	want := &Record{
		ID:        "test-batch",
		SourceDir: "/tmp/source",
		CreatedAt: "2026-01-15T10:30:00Z",
		Entries: []Entry{
			{TaskFile: "tasks/agent/one.yaml", WorkspaceID: "ws-1", Branch: "agent/one"},
			{TaskFile: "tasks/agent/two.yaml", WorkspaceID: "ws-2", Branch: "agent/two"},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("LoadRecord() mismatch (-want +got):\n%s", diff)
	}
}

func TestLoadOrCreate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	id := "test-batch-id"

	t.Run("creates_when_missing", func(t *testing.T) {
		rec, err := LoadOrCreate(dir, id, "/some/repo", time.Now())
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, id, rec.ID)
		assert.Eq(t, rec.SourceDir, "/some/repo")
		assert.Zero(t, len(rec.Entries))
	})

	t.Run("loads_existing", func(t *testing.T) {
		rec, _ := LoadOrCreate(dir, id, "/some/repo", time.Now())
		rec.Entries = append(rec.Entries, Entry{WorkspaceID: "ws-1"})
		assert.ErrVal(t, SaveRecord(dir, rec)).Nil().Fatal()

		loaded, err := LoadOrCreate(dir, id, "/some/repo", time.Now())
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, len(loaded.Entries), 1)
	})
}

func TestBatch_LoadRecord_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		dataDir string
		id      string
	}{
		{"not_found", "testdata", "nonexistent"},
		{"corrupt_json", "testdata", "corrupt"},
		{"empty_datadir", t.TempDir(), "anything"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := LoadRecord(tt.dataDir, tt.id)
			assert.ErrVal(t, err).NotNil().Fatal()
		})
	}
}

func TestBatch_ReadRecords(t *testing.T) {
	t.Parallel()
	recs, err := ReadRecords("testdata", "batches_many")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, 3, len(recs))
}

func TestAddEntry_concurrent_keepsAllEntries(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	const total = 24

	var wg sync.WaitGroup
	errs := make([]error, total)
	for i := range total {
		wg.Go(func() {
			errs[i] = AddEntry(dataDir, "batch-1", "/src", time.Now(), Entry{WorkspaceID: fmt.Sprintf("ws-%02d", i)})
		})
	}
	wg.Wait()

	for _, err := range errs {
		assert.ErrVal(t, err).Nil().Fatal()
	}
	rec, err := LoadRecord(dataDir, "batch-1")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, rec.SourceDir, "/src")
	seen := make(map[string]bool)
	for _, entry := range rec.Entries {
		seen[entry.WorkspaceID] = true
	}
	assert.Eq(t, len(seen), total)
}

func TestEntry_Name(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		entry Entry
		want  string
	}{
		{"series", Entry{Series: "task-a"}, "task-a"},
		{"branch_of_an_older_record", Entry{Branch: "agent/a"}, "agent/a"},
		{"series_wins", Entry{Series: "task-a", Branch: "agent/a"}, "task-a"},
		{"neither", Entry{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Eq(t, tt.entry.Name(), tt.want)
		})
	}
}

func TestEntry_json_keepsBothKeys(t *testing.T) {
	t.Parallel()

	var old Record
	err := json.Unmarshal([]byte(`{"id":"b1","entries":[{"workspace_id":"ws-1","branch":"agent/a"}]}`), &old)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, old.Entries[0].Name(), "agent/a")

	data, err := json.Marshal(Entry{WorkspaceID: "ws-2", Series: "task-b"})
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, string(data), `{"task_file":"","workspace_id":"ws-2","series":"task-b"}`)
}

func TestRecord_invalidID_failsAndTouchesNoFile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func(dataDir string) error
	}{
		{
			name: "add_entry",
			call: func(dataDir string) error {
				return AddEntry(dataDir, "../x", "/src", time.Now(), Entry{WorkspaceID: "ws-1"})
			},
		},
		{
			name: "load_record",
			call: func(dataDir string) error {
				_, err := LoadRecord(dataDir, "../x")
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dataDir := filepath.Join(t.TempDir(), "data")
			assert.ErrVal(t, os.MkdirAll(dataDir, 0o755)).Nil().Fatal()
			outside := filepath.Join(dataDir, "x.json")
			assert.ErrVal(t, os.WriteFile(outside, []byte(`{"id":"x"}`), 0o644)).Nil().Fatal()

			err := tt.call(dataDir)

			assert.ErrVal(t, err).Contains("invalid batch ID '../x'").Fatal()
			assert.NoPathExists(t, filepath.Join(dataDir, "batches"))
			assert.NoPathExists(t, filepath.Join(dataDir, "x.lock"))
			assert.Eq(t, testutil.ReadFile(t, outside), `{"id":"x"}`)
		})
	}
}
