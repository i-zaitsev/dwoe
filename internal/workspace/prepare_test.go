// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func gitLines(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := gitOutput(args...)
	assert.ErrVal(t, err).Nil().Fatal()
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func headOf(t *testing.T, dir string) string {
	t.Helper()
	return gitLines(t, "-C", dir, "rev-parse", "HEAD")[0]
}

// dirtySource returns a repository with tracked files, a tracked link and a
// tracked .DS_Store, and then a modified tracked file, an untracked file, an
// ignored file and a .env on top.
func dirtySource(t *testing.T) string {
	t.Helper()
	src := testutil.GitRepo(t, map[string]string{
		"main.go":    "package main",
		"pkg/lib.go": "package pkg",
		".gitignore": "ignored.txt\n",
		".DS_Store":  "finder",
	})
	assert.ErrVal(t, os.Symlink("main.go", filepath.Join(src, "link.go"))).Nil().Fatal()
	testutil.Git(t, src, "add", "link.go")
	testutil.Git(t, src, "commit", "--quiet", "-m", "add link")
	testutil.WriteFile(t, filepath.Join(src, "main.go"), "package main // dirty")
	testutil.WriteFile(t, filepath.Join(src, "untracked.txt"), "untracked")
	testutil.WriteFile(t, filepath.Join(src, "ignored.txt"), "ignored")
	testutil.WriteFile(t, filepath.Join(src, ".env"), "TOKEN=secret")
	return src
}

func TestPrepare_localRepo_clonesCommittedFiles(t *testing.T) {
	src := dirtySource(t)
	xdg := t.TempDir()
	testutil.WriteFile(t, filepath.Join(xdg, "git", "ignore"), ".DS_Store\n")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	srcStatus := testutil.Git(t, src, "status", "--porcelain", "--ignored")
	srcRefs := testutil.Git(t, src, "for-each-ref")
	dst := filepath.Join(t.TempDir(), "workspace")

	base, err := Prepare(Source{Dir: src}, dst, Author{})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, base, headOf(t, src))
	assert.Eq(t, headOf(t, dst), base)
	assert.NoDiff(t,
		[]string{".DS_Store", ".gitignore", "link.go", "main.go", "pkg/lib.go"},
		gitLines(t, "-C", dst, "ls-files"),
	)
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(dst, "main.go")), "package main")
	assert.PathExists(t, filepath.Join(dst, ".DS_Store"))
	for _, name := range []string{"untracked.txt", "ignored.txt", ".env"} {
		assert.NoPathExists(t, filepath.Join(dst, name))
	}
	info, err := os.Lstat(filepath.Join(dst, "link.go"))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, info.Mode()&fs.ModeSymlink != 0)
	assert.Len(t, gitLines(t, "-C", dst, "status", "--porcelain", "--ignored"), 0)
	assert.Len(t, gitLines(t, "-C", dst, "remote"), 0)
	assert.Eq(t, testutil.Git(t, src, "status", "--porcelain", "--ignored"), srcStatus)
	assert.Eq(t, testutil.Git(t, src, "for-each-ref"), srcRefs)
	assertNoSharedObjects(t, dst)
}

func assertNoSharedObjects(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(dir, ".git", "objects"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			t.Errorf("object file %s has %d links", path, st.Nlink)
		}
		return nil
	})
	assert.ErrVal(t, err).Nil().Fatal()
}

func TestPrepare_localSource_refused(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		source  func(t *testing.T) string
		wantErr string
	}{
		{
			name:    "plain_folder",
			source:  func(t *testing.T) string { return t.TempDir() },
			wantErr: "is not a git repository: dwoe clones its source.\nRun git init and commit there, or start without a source.",
		},
		{
			name: "subfolder_of_repo",
			source: func(t *testing.T) string {
				repo := testutil.GitRepo(t, map[string]string{"sub/a.txt": "a"})
				return filepath.Join(repo, "sub")
			},
			wantErr: "is not a git repository: dwoe clones its source.",
		},
		{
			name: "no_commit",
			source: func(t *testing.T) string {
				dir := t.TempDir()
				testutil.Git(t, dir, "init", "--quiet")
				return dir
			},
			wantErr: "has no commit yet: commit there first",
		},
		{
			name:    "missing",
			source:  func(t *testing.T) string { return filepath.Join(t.TempDir(), "nope") },
			wantErr: "is not a git repository",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := tt.source(t)

			_, err := Prepare(Source{Dir: src}, filepath.Join(t.TempDir(), "workspace"), Author{})

			assert.ErrVal(t, err).Contains("the source " + src + " " + tt.wantErr).Fatal()
		})
	}
}

func TestPrepare_noSource_oneEmptyCommit(t *testing.T) {
	t.Parallel()

	dst := filepath.Join(t.TempDir(), "workspace")

	base, err := Prepare(Source{}, dst, Author{Name: "Dev", Email: "dev@test.dev"})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, base, headOf(t, dst))
	assert.Len(t, gitLines(t, "-C", dst, "log", "--oneline"), 1)
	assert.Len(t, gitLines(t, "-C", dst, "ls-files"), 0)
	assert.NoDiff(t, []string{"Dev <dev@test.dev>"}, gitLines(t, "-C", dst, "log", "--format=%an <%ae>"))
	entries, err := os.ReadDir(dst)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, entries, 1)
}

func TestPrepare_globalHooks_areNotUsed(t *testing.T) {
	tests := []struct {
		name   string
		config func(hooks string) string
		source func(t *testing.T) Source
	}{
		{"hooks_path_no_source", func(hooks string) string {
			return "[core]\n\thooksPath = " + hooks + "\n"
		}, func(*testing.T) Source { return Source{} }},
		{"init_template_no_source", func(hooks string) string {
			return "[init]\n\ttemplateDir = " + filepath.Dir(hooks) + "\n"
		}, func(*testing.T) Source { return Source{} }},
		{"hooks_path_local", func(hooks string) string {
			return "[core]\n\thooksPath = " + hooks + "\n"
		}, func(t *testing.T) Source { return Source{Dir: testutil.GitRepo(t, nil)} }},
		{"init_template_local", func(hooks string) string {
			return "[init]\n\ttemplateDir = " + filepath.Dir(hooks) + "\n"
		}, func(t *testing.T) Source { return Source{Dir: testutil.GitRepo(t, nil)} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := tt.source(t)
			hooks := filepath.Join(t.TempDir(), "hooks")
			marker := filepath.Join(t.TempDir(), "ran")
			for _, hook := range []string{"pre-commit", "post-checkout"} {
				testutil.WriteFile(t, filepath.Join(hooks, hook), "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
				assert.ErrVal(t, os.Chmod(filepath.Join(hooks, hook), 0o755)).Nil().Fatal()
			}
			global := filepath.Join(t.TempDir(), "gitconfig")
			testutil.WriteFile(t, global, tt.config(hooks))
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			dst := filepath.Join(t.TempDir(), "workspace")

			base, err := Prepare(src, dst, Author{})

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, base, headOf(t, dst))
			assert.NoPathExists(t, marker)
			assert.NoPathExists(t, filepath.Join(dst, ".git", "hooks", "pre-commit"))
		})
	}
}

func TestChanges(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		base        func(first, second string) string
		wantCommits []string
	}{
		{"from_base", func(first, _ string) string { return first }, []string{"add tests", "add feature"}},
		{"empty_base_uses_root", func(string, string) string { return "" }, []string{"add tests", "add feature"}},
		{"later_base", func(_, second string) string { return second }, []string{"add tests"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t, "Agent", "agent@test.dev")
			first := headOf(t, dir)
			addCommit(t, dir, "feature.go", "package main", "add feature")
			second := headOf(t, dir)
			addCommit(t, dir, "feature_test.go", "package main_test", "add tests")

			info, err := Changes(dir, tt.base(first, second))

			assert.ErrVal(t, err).Nil().Fatal()
			messages := make([]string, len(info.Commits))
			for i, c := range info.Commits {
				messages[i] = c.Message
			}
			assert.NoDiff(t, tt.wantCommits, messages)
			assert.Contains(t, info.Stat, "feature_test.go")
			assert.Contains(t, info.Diff, "package main_test")
		})
	}
}

func TestChanges_noCommits_isEmpty(t *testing.T) {
	t.Parallel()

	dir := initTestRepo(t, "Agent", "agent@test.dev")

	info, err := Changes(dir, headOf(t, dir))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, &DiffInfo{}, info)
}

func TestPatches_fromBase_skipEarlierCommits(t *testing.T) {
	t.Parallel()

	wsDir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, wsDir, "setup.go", "package main", "Setup")
	base := headOf(t, wsDir)
	addCommit(t, wsDir, "feature.go", "package main", "Add feature")

	outDir := filepath.Join(t.TempDir(), "patches")
	n, err := ExportPatches(wsDir, base, outDir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	patches, err := filepath.Glob(filepath.Join(outDir, "*.patch"))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, patches, 1)
	assert.Contains(t, filepath.Base(patches[0]), "Add-feature")

	file := filepath.Join(t.TempDir(), "series.mbox")
	n, err = ExportMbox(wsDir, base, file)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	mbox := testutil.ReadFile(t, file)
	assert.Contains(t, mbox, "Add feature")
	assert.False(t, strings.Contains(mbox, "Subject: [PATCH] Setup"))
}
