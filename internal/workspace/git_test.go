// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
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

func TestGit_CopyLocalDir(t *testing.T) {
	t.Parallel()
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	err := CopyLocalDir(srcDir, dstDir)
	assert.ErrVal(t, err).Nil().Fatal()
}

func TestCopyTree_PreservesGit(t *testing.T) {
	t.Parallel()
	srcDir := t.TempDir()
	dstDir := filepath.Join(t.TempDir(), "dest")

	testutil.WriteFile(t, filepath.Join(srcDir, ".git", "HEAD"), "ref: refs/heads/main\n")

	assert.ErrVal(t, CopyTree(srcDir, dstDir)).Nil().Fatal()
	assert.PathExists(t, filepath.Join(dstDir, ".git", "HEAD"))
}

func TestGit_CloneCopyErrors(t *testing.T) {
	t.Parallel()
	tests := map[string]func(dir string) error{
		"clone/invalid_url": func(dir string) error {
			return CloneRepo("not-a-url", dir, "main")
		},
		"copy/bad_src": func(dir string) error {
			return CopyLocalDir("/no/such/dir", dir)
		},
	}
	for name, testFn := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tmpDir := t.TempDir()
			assert.ErrVal(t, testFn(tmpDir)).NotNil().Fatal()
		})
	}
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

func TestExportPatches_again_replacesTheOldFiles(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "one.go", "package main", "First title")
	outDir := filepath.Join(t.TempDir(), "patches")
	_, err := ExportPatches(wsDir, "", outDir)
	assert.ErrVal(t, err).Nil().Fatal()
	mustGit(t, "-C", wsDir, "commit", "--amend", "-m", "Second title")

	n, err := ExportPatches(wsDir, "", outDir)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	patches, _ := filepath.Glob(filepath.Join(outDir, "*.patch"))
	assert.Len(t, patches, 1)
	assert.Contains(t, filepath.Base(patches[0]), "Second-title")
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

func TestWalkDir(t *testing.T) {
	t.Parallel()

	t.Run("empty_dir", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		files, err := walkDir(dir, ".git")
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Zero(t, len(files))
	})

	t.Run("nested_files", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		testutil.WriteFile(t, filepath.Join(dir, "a.txt"), "a")
		testutil.WriteFile(t, filepath.Join(dir, "sub", "b.txt"), "b")

		files, err := walkDir(dir)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, len(files), 2)
		want := map[string]bool{"a.txt": true, filepath.Join("sub", "b.txt"): true}
		for _, f := range files {
			if !want[f] {
				t.Errorf("unexpected file: %s", f)
			}
		}
	})

	t.Run("excludes_git", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		testutil.WriteFile(t, filepath.Join(dir, "file.txt"), "ok")
		testutil.WriteFile(t, filepath.Join(dir, ".git", "config"), "hidden")
		testutil.WriteFile(t, filepath.Join(dir, ".git", "objects", "x"), "obj")

		files, err := walkDir(dir, ".git")
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, len(files), 1)
		assert.Eq(t, files[0], "file.txt")
	})

	t.Run("nonexistent_dir", func(t *testing.T) {
		t.Parallel()
		_, err := walkDir("/no/such/dir")
		assert.ErrVal(t, err).NotNil().Fatal()
	})

	t.Run("file_not_dir", func(t *testing.T) {
		t.Parallel()
		f := filepath.Join(t.TempDir(), "file.txt")
		testutil.WriteFile(t, f, "x")
		_, err := walkDir(f)
		assert.ErrVal(t, err).NotNil().Fatal()
	})
}

func mustGit(t *testing.T, args ...string) {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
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

func TestExport_uncommittedWork(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare func(t *testing.T, dir string)
		wantErr bool
	}{
		{
			name: "staged_tracked_change_fails",
			prepare: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, "file.txt"), "changed")
				mustGit(t, "-C", dir, "add", "file.txt")
			},
			wantErr: true,
		},
		{
			name: "modified_tracked_file_fails",
			prepare: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, "file.txt"), "changed")
			},
			wantErr: true,
		},
		{
			name: "untracked_file_only_ok",
			prepare: func(t *testing.T, dir string) {
				testutil.WriteFile(t, filepath.Join(dir, "PROGRESS.md"), "notes")
			},
		},
		{
			name:    "clean_ok",
			prepare: func(*testing.T, string) {},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wsDir := initTestRepo(t, "Agent", "agent@test.dev")
			tc.prepare(t, wsDir)
			out := t.TempDir()
			exports := map[string]func() (int, error){
				"patches": func() (int, error) { return ExportPatches(wsDir, "", filepath.Join(out, "series")) },
				"mbox":    func() (int, error) { return ExportMbox(wsDir, "", filepath.Join(out, "series.mbox")) },
			}
			for form, export := range exports {
				n, err := export()

				if tc.wantErr {
					assert.ErrVal(t, err).Contains("uncommitted changes").Fatal()
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", form, err)
				}
				assert.Zero(t, n)
			}
			assert.NoPathExists(t, filepath.Join(out, "series"))
			assert.NoPathExists(t, filepath.Join(out, "series.mbox"))
		})
	}
}

// plantCommand makes the repository in dir run a command that creates the
// returned marker file whenever git uses the given config key.
func plantCommand(t *testing.T, dir, key string) string {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "planted.sh")
	testutil.WriteFile(t, script, "#!/bin/sh\ntouch "+marker+"\n")
	assert.ErrVal(t, os.Chmod(script, 0o755)).Nil().Fatal()
	mustGit(t, "-C", dir, "config", key, script)
	return marker
}

func TestWorkspaceGit_ignoresCommandsFromWorkspaceConfig(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  string
		read func(t *testing.T, wsDir string)
	}{
		{"export_fsmonitor", "core.fsmonitor", func(t *testing.T, wsDir string) {
			_, err := ExportPatches(wsDir, "", filepath.Join(t.TempDir(), "series"))
			assert.ErrVal(t, err).Nil().Fatal()
		}},
		{"changes_external_diff", "diff.external", func(t *testing.T, wsDir string) {
			addCommit(t, wsDir, "feature.go", "package main", "Add feature")
			info, err := Changes(wsDir, "")
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Contains(t, info.Diff, "feature.go")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wsDir := initTestRepo(t, "Agent", "agent@test.dev")
			marker := plantCommand(t, wsDir, tt.key)

			tt.read(t, wsDir)

			assert.NoPathExists(t, marker)
		})
	}
}

func TestGitOutput_ignoresWhatGitPrintsToStderr(t *testing.T) {
	t.Setenv("GIT_TRACE", "1")
	dst := filepath.Join(t.TempDir(), "workspace")

	base, err := Prepare(Source{Dir: t.TempDir()}, dst, Author{})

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
