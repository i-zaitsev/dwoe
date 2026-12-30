// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestMain(m *testing.M) {
	_, err := exec.Command("git", "version").CombinedOutput()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "git unavailable: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func TestExportPatches(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "feature.go", "package main", "Add feature")
	addCommit(t, wsDir, "feature_test.go", "package main", "Add tests")

	outDir := filepath.Join(t.TempDir(), "patches")
	n, err := ExportPatches(wsDir, "", outDir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 2)

	patches, _ := filepath.Glob(filepath.Join(outDir, "*.patch"))
	assert.Eq(t, len(patches), 2)

	for _, p := range patches {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read patch %s: %v", p, err)
		}
		if len(data) == 0 {
			t.Fatalf("patch %s is empty", p)
		}
	}
}

func TestExportPatches_NoAgentCommits(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")

	outDir := filepath.Join(t.TempDir(), "patches")
	n, err := ExportPatches(wsDir, "", outDir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Zero(t, n)
	assert.NoPathExists(t, outDir)
}

func TestExportPatches_again_stopsAndLeavesTheOldFiles(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "one.go", "package main", "First title")
	outDir := filepath.Join(t.TempDir(), "patches")
	_, err := ExportPatches(wsDir, "", outDir)
	assert.ErrVal(t, err).Nil().Fatal()
	mustGit(t, "-C", wsDir, "commit", "--amend", "-m", "Second title")

	n, err := ExportPatches(wsDir, "", outDir)

	assert.ErrVal(t, err).Is(fs.ErrExist).Fatal()
	assert.Zero(t, n)
	patches, _ := filepath.Glob(filepath.Join(outDir, "*.patch"))
	assert.Len(t, patches, 1)
	assert.Contains(t, filepath.Base(patches[0]), "First-title")
}

func TestExportPatches_subjectLikeAnExistingFile_cannotOverwrite(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "one.go", "package main", "Notes")
	outDir := t.TempDir()
	mine := filepath.Join(outDir, "0001-Notes.patch")
	testutil.WriteFile(t, mine, "my own file")

	_, err := ExportPatches(wsDir, "", outDir)

	assert.ErrVal(t, err).Is(fs.ErrExist).Fatal()
	data, err := os.ReadFile(mine)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, string(data), "my own file")
}

func TestExport_historyThatCannotBeExported_stops(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, dir string) (base string)
		want    error
	}{
		{
			name: "merge_commit",
			prepare: func(t *testing.T, dir string) string {
				base := headOf(t, dir)
				mustGit(t, "-C", dir, "checkout", "--quiet", "-b", "side")
				addCommit(t, dir, "side.go", "package side", "Side work")
				mustGit(t, "-C", dir, "checkout", "--quiet", "main")
				addCommit(t, dir, "main.go", "package main", "Main work")
				mustGit(t, "-C", dir, "merge", "--quiet", "--no-edit", "side")
				return base
			},
			want: ErrMerge,
		},
		{
			name: "amended_start_commit",
			prepare: func(t *testing.T, dir string) string {
				base := headOf(t, dir)
				mustGit(t, "-C", dir, "commit", "--quiet", "--amend", "-m", "Rewritten start")
				addCommit(t, dir, "a.go", "package a", "Add a")
				return base
			},
			want: ErrNoStart,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wsDir := initTestRepo(t, "Agent", "agent@test.dev")
			base := tc.prepare(t, wsDir)
			out := t.TempDir()

			_, errPatches := ExportPatches(wsDir, base, filepath.Join(out, "series"))
			_, errMbox := ExportMbox(wsDir, base, filepath.Join(out, "series.mbox"))

			assert.ErrVal(t, errPatches).Is(tc.want)
			assert.ErrVal(t, errMbox).Is(tc.want)
			entries, err := os.ReadDir(out)
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Len(t, entries, 0)
		})
	}
}

func TestExport_unreadableWorkspace_stopsAndCreatesNothing(t *testing.T) {
	t.Parallel()

	wsDir := damagedRepo(t)
	out := filepath.Join(t.TempDir(), "out")

	_, errPatches := ExportPatches(wsDir, "", filepath.Join(out, "series"))
	_, errMbox := ExportMbox(wsDir, "", filepath.Join(out, "series.mbox"))

	assert.ErrVal(t, errPatches).As(new(*ReadError))
	assert.ErrVal(t, errMbox).As(new(*ReadError))
	assert.NoPathExists(t, out)
}

func TestExportMbox_existingFile_stops(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "one.go", "package one", "Add one")
	file := filepath.Join(t.TempDir(), "series.mbox")
	testutil.WriteFile(t, file, "my own mail")

	n, err := ExportMbox(wsDir, "", file)

	assert.ErrVal(t, err).Is(fs.ErrExist).Fatal()
	assert.Zero(t, n)
	data, err := os.ReadFile(file)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, string(data), "my own mail")
}

func TestExportMbox_lastHunkEndsWithEmptyContextLine_applies(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "notes.txt", "a\nb\n\n", "Add notes")
	base := headOf(t, wsDir)
	targetDir := filepath.Join(t.TempDir(), "target")
	mustGit(t, "clone", "--quiet", wsDir, targetDir)
	addCommit(t, wsDir, "notes.txt", "a\nc\n\n", "Change notes")
	file := filepath.Join(t.TempDir(), "series.mbox")

	n, err := ExportMbox(wsDir, base, file)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	data, err := os.ReadFile(file)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, strings.HasSuffix(string(data), "\n \n"))
	mustGit(t, "-C", targetDir, "-c", "user.name=Owner", "-c", "user.email=owner@test.dev", "am", file)
	got, err := os.ReadFile(filepath.Join(targetDir, "notes.txt"))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, string(got), "a\nc\n\n")
}

func TestExportMbox_appliesCleanly(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "one.go", "package one", "Add one")
	addCommit(t, wsDir, "two.go", "package two", "Add two")
	file := filepath.Join(t.TempDir(), "nested", "series.mbox")

	n, err := ExportMbox(wsDir, "", file)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 2)
	targetDir := initTestRepo(t, "Owner", "owner@test.dev")
	mustGit(t, "-C", targetDir, "am", file)
	out, err := gitOutput("-C", targetDir, "log", "--format=%s", "-2")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, out, "Add two\nAdd one")
}

func TestExport_manyWorkspacesAtOnce_shareNothing(t *testing.T) {
	t.Parallel()

	const count = 6
	out := t.TempDir()
	wsDirs := make([]string, count)
	for i := range count {
		wsDirs[i] = initTestRepo(t, "Agent", "agent@test.dev")
		addCommit(t, wsDirs[i], fmt.Sprintf("f%d.go", i), "package main", fmt.Sprintf("Work %d", i))
	}

	var wg sync.WaitGroup
	errs := make([]error, 2*count)
	for i := range count {
		wg.Go(func() {
			_, errs[2*i] = ExportPatches(wsDirs[i], "", filepath.Join(out, fmt.Sprintf("run-%d", i)))
		})
		wg.Go(func() {
			_, errs[2*i+1] = ExportMbox(wsDirs[i], "", filepath.Join(out, fmt.Sprintf("run-%d.mbox", i)))
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("export %d: %v", i, err)
		}
	}
	for i := range count {
		patches, _ := filepath.Glob(filepath.Join(out, fmt.Sprintf("run-%d", i), "*.patch"))
		assert.Len(t, patches, 1)
		assert.PathExists(t, filepath.Join(out, fmt.Sprintf("run-%d.mbox", i)))
	}
}

func TestExportPatches_PatchesApplyCleanly(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "new.go", "package new", "Add new file")

	outDir := filepath.Join(t.TempDir(), "patches")
	n, err := ExportPatches(wsDir, "", outDir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)

	targetDir := initTestRepo(t, "Owner", "owner@test.dev")

	patches, _ := filepath.Glob(filepath.Join(outDir, "*.patch"))
	args := append([]string{"-C", targetDir, "am"}, patches...)
	mustGit(t, args...)

	if _, err := os.Stat(filepath.Join(targetDir, "new.go")); err != nil {
		t.Fatal("expected new.go after applying patches")
	}

	out, _ := exec.Command("git", "-C", targetDir, "log", "--oneline").CombinedOutput()
	assert.Contains(t, string(out), "Add new file")
}

func TestValidateGitURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		url     string
		wantErr bool
	}{
		{"https://github.com/user/repo.git", false},
		{"http://github.com/user/repo.git", false},
		{"https://github.com/user/repo", false},
		{"git@github.com:user/repo.git", false},
		{"git@gitlab.com:group/sub/repo.git", false},
		{"user@host:path", false},
		{"", true},
		{"not-a-url", true},
		{"/some/local/path", true},
		{"ftp://example.com/repo.git", true},
		{"just-words", true},
		{"--upload-pack=cmd@host:path", true},
		{"-u@host:path", true},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			t.Parallel()
			err := validateGitURL(tt.url)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateGitURL(%q) error = %v, wantErr %v", tt.url, err, tt.wantErr)
			}
		})
	}
}

// mustGit runs git with args and without its automatic maintenance. A commit
// starts that in the background, and it keeps a lock file in the repository
// for a moment, which a test that lists the repository would see.
func mustGit(t *testing.T, args ...string) {
	t.Helper()
	full := append([]string{"-c", "maintenance.auto=false"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func initTestRepo(t *testing.T, name, email string) string {
	t.Helper()
	dir := t.TempDir()
	mustGit(t, "init", dir, "--initial-branch", "main")
	mustGit(t, "-C", dir, "config", "user.name", name)
	mustGit(t, "-C", dir, "config", "user.email", email)
	testutil.WriteFile(t, filepath.Join(dir, "file.txt"), "original")
	mustGit(t, "-C", dir, "add", ".")
	mustGit(t, "-C", dir, "commit", "-m", "Initial commit")
	return dir
}

func addCommit(t *testing.T, dir, file, content, msg string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(dir, file), content)
	mustGit(t, "-C", dir, "add", ".")
	mustGit(t, "-C", dir, "commit", "-m", msg)
}

func TestExport_uncommittedWork_isNotExported(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, dir string)
	}{
		{
			name: "staged_tracked_change",
			prepare: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, "file.txt"), "uncommitted-edit")
				mustGit(t, "-C", dir, "add", "file.txt")
			},
		},
		{
			name: "modified_tracked_file",
			prepare: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, "file.txt"), "uncommitted-edit")
			},
		},
		{
			name: "untracked_file",
			prepare: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, "PROGRESS.md"), "notes")
			},
		},
		{
			name:    "clean",
			prepare: func(*testing.T, string) {},
		},
	}
	for _, tc := range tests {
		for _, commits := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/commits=%d", tc.name, commits), func(t *testing.T) {
				t.Parallel()
				wsDir := initTestRepo(t, "Agent", "agent@test.dev")
				if commits > 0 {
					addCommit(t, wsDir, "a.go", "package a", "Add a")
				}
				tc.prepare(t, wsDir)
				out := t.TempDir()
				series, mbox := filepath.Join(out, "series"), filepath.Join(out, "series.mbox")

				nPatches, errPatches := ExportPatches(wsDir, "", series)
				nMbox, errMbox := ExportMbox(wsDir, "", mbox)

				assert.ErrVal(t, errPatches).Nil().Fatal()
				assert.ErrVal(t, errMbox).Nil().Fatal()
				assert.Eq(t, nPatches, commits)
				assert.Eq(t, nMbox, commits)
				if commits == 0 {
					assert.NoPathExists(t, series)
					assert.NoPathExists(t, mbox)
					return
				}
				entries, err := os.ReadDir(series)
				assert.ErrVal(t, err).Nil().Fatal()
				assert.Len(t, entries, 1)
				assert.Eq(t, entries[0].Name(), "0001-Add-a.patch")
				data, err := os.ReadFile(mbox)
				assert.ErrVal(t, err).Nil().Fatal()
				assert.False(t, strings.Contains(string(data), "PROGRESS.md"))
				assert.False(t, strings.Contains(string(data), "uncommitted-edit"))
			})
		}
	}
}

func TestGitOutput_ignoresWhatGitPrintsToStderr(t *testing.T) {
	t.Setenv("GIT_TRACE", "1")
	dst := filepath.Join(t.TempDir(), "workspace")

	base, err := Prepare(Source{}, dst, Author{})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, len(base), 40)
	assert.False(t, strings.ContainsAny(base, " \n"))
}

func TestExportPatches_relativeDir_writesThere(t *testing.T) {
	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "feature.go", "package main", "Add feature")
	t.Chdir(t.TempDir())

	n, err := ExportPatches(wsDir, "", "./patches")

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	found, err := filepath.Glob(filepath.Join("patches", "*.patch"))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, found, 1)
	assert.NoPathExists(t, filepath.Join(wsDir, "patches"))
}
