// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestCloneRepo_invalidURL(t *testing.T) {
	t.Parallel()
	assert.ErrVal(t, CloneRepo("not-a-url", t.TempDir(), "main")).NotNil().Fatal()
}

func TestCloneLocal_keepsCommitsOnly(t *testing.T) {
	t.Parallel()

	src := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, src, "feature.go", "package main", "Add feature")
	testutil.WriteFile(t, filepath.Join(src, "left.txt"), "not committed")
	dst := filepath.Join(t.TempDir(), "child")

	err := CloneLocal(src, dst)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, headOf(t, dst), headOf(t, src))
	assert.Len(t, gitLines(t, "-C", dst, "log", "--oneline"), 2)
	assert.PathExists(t, filepath.Join(dst, "feature.go"))
	assert.NoPathExists(t, filepath.Join(dst, "left.txt"))
}

func TestCloneLocal_plantedSettings_areNotCarried(t *testing.T) {
	t.Parallel()

	src := initTestRepo(t, "Agent", "agent@test.dev")
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "planted.sh")
	testutil.WriteFile(t, script, "#!/bin/sh\ntouch "+marker+"\n")
	assert.ErrVal(t, os.Chmod(script, 0o755)).Nil().Fatal()
	hooks := filepath.Join(t.TempDir(), "hooks")
	for _, dir := range []string{hooks, filepath.Join(src, ".git", "hooks")} {
		for _, hook := range []string{"post-checkout", "pre-commit", "post-merge"} {
			testutil.WriteFile(t, filepath.Join(dir, hook), "#!/bin/sh\ntouch "+marker+"\n")
			assert.ErrVal(t, os.Chmod(filepath.Join(dir, hook), 0o755)).Nil().Fatal()
		}
	}
	keys := map[string]string{
		"core.fsmonitor": script,
		"core.hooksPath": hooks,
		"gpg.program":    script,
	}
	for key, val := range keys {
		mustGit(t, "-C", src, "config", key, val)
	}
	dst := filepath.Join(t.TempDir(), "child")

	err := CloneLocal(src, dst)

	assert.ErrVal(t, err).Nil().Fatal()
	for key := range keys {
		_, errGet := gitOutput("-C", dst, "config", "--local", "--get", key)
		assert.ErrVal(t, errGet).NotNil()
	}
	assert.NoPathExists(t, filepath.Join(dst, ".git", "hooks", "post-checkout"))
	assert.NoPathExists(t, marker)
}

func TestCloneLocal_unusualParents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		parent func(t *testing.T) string
	}{
		{"packed_refs", func(t *testing.T) string {
			dir := initTestRepo(t, "Agent", "agent@test.dev")
			addCommit(t, dir, "feature.go", "package main", "Add feature")
			mustGit(t, "-C", dir, "pack-refs", "--all")
			return dir
		}},
		{"shallow", func(t *testing.T) string {
			src := initTestRepo(t, "Owner", "owner@test.dev")
			addCommit(t, src, "feature.go", "package main", "Add feature")
			dir := filepath.Join(t.TempDir(), "shallow")
			mustGit(t, "clone", "--quiet", "--depth", "1", "file://"+src, dir)
			return dir
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			parent := tt.parent(t)
			dst := filepath.Join(t.TempDir(), "child")

			err := CloneLocal(parent, dst)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, headOf(t, dst), headOf(t, parent))
		})
	}
}

func TestProgress(t *testing.T) {
	t.Parallel()

	dir := initTestRepo(t, "Agent", "agent@test.dev")
	base := headOf(t, dir)
	addCommit(t, dir, "a.go", "package a", "Add a")
	addCommit(t, dir, "b.go", "package b", "Add b")

	head, n, err := Progress(dir, base)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, head, headOf(t, dir))
	assert.Eq(t, n, 2)
}
