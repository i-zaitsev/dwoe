// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"os"
	"path/filepath"
	"strings"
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

func TestPrepare_localDir_commitsBaseline(t *testing.T) {
	t.Parallel()

	src := t.TempDir()
	testutil.WriteFile(t, filepath.Join(src, "main.go"), "package main")
	testutil.WriteFile(t, filepath.Join(src, "pkg", "lib.go"), "package pkg")
	testutil.WriteFile(t, filepath.Join(src, ".git", "config"), "[core]")
	dst := filepath.Join(t.TempDir(), "workspace")

	base, err := Prepare(Source{
		Dir: src,
		Files: map[string][]byte{
			"TASK.md":   []byte("do it"),
			"CLAUDE.md": []byte("rules"),
		},
	}, dst, Author{Name: "Dev", Email: "dev@test.dev"})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, base, headOf(t, dst))
	assert.NoDiff(t,
		[]string{"CLAUDE.md", "TASK.md", "main.go", "pkg/lib.go"},
		gitLines(t, "-C", dst, "ls-files"),
	)
	assert.Len(t, gitLines(t, "-C", dst, "status", "--porcelain"), 0)
	assert.NoDiff(t, []string{"main"}, gitLines(t, "-C", dst, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.NoDiff(t, []string{"Dev <dev@test.dev>"}, gitLines(t, "-C", dst, "log", "--format=%an <%ae>"))
}

func TestPrepare_globalHooks_areNotUsed(t *testing.T) {
	tests := []struct {
		name   string
		config func(hooks string) string
	}{
		{"hooks_path", func(hooks string) string {
			return "[core]\n\thooksPath = " + hooks + "\n"
		}},
		{"init_template", func(hooks string) string {
			return "[init]\n\ttemplateDir = " + filepath.Dir(hooks) + "\n"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hooks := filepath.Join(t.TempDir(), "hooks")
			testutil.WriteFile(t, filepath.Join(hooks, "pre-commit"), "#!/bin/sh\nexit 1\n")
			assert.ErrVal(t, os.Chmod(filepath.Join(hooks, "pre-commit"), 0o755)).Nil().Fatal()
			global := filepath.Join(t.TempDir(), "gitconfig")
			testutil.WriteFile(t, global, tt.config(hooks))
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			dst := filepath.Join(t.TempDir(), "workspace")

			base, err := Prepare(Source{Dir: t.TempDir()}, dst, Author{})

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, base, headOf(t, dst))
			assert.NoPathExists(t, filepath.Join(dst, ".git", "hooks", "pre-commit"))
		})
	}
}

func TestPrepare_emptySourceAndAuthor_stillHasBase(t *testing.T) {
	t.Parallel()

	dst := filepath.Join(t.TempDir(), "workspace")

	base, err := Prepare(Source{Dir: t.TempDir()}, dst, Author{})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, base, headOf(t, dst))
	assert.Len(t, gitLines(t, "-C", dst, "log", "--oneline"), 1)
}

func TestBaseline_existingRepo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		files       map[string][]byte
		wantCommits int
	}{
		{"no_files_keeps_head", nil, 1},
		{"files_are_committed_on_top", map[string][]byte{"TASK.md": []byte("do it")}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t, "Owner", "owner@test.dev")

			base, err := baseline(dir, tt.files, Author{})

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, base, headOf(t, dir))
			assert.Len(t, gitLines(t, "-C", dir, "log", "--oneline"), tt.wantCommits)
			assert.Len(t, gitLines(t, "-C", dir, "status", "--porcelain"), 0)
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
