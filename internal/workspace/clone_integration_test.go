// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build integration

package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/pkg/assert"
)

func TestGit_CloneRepo(t *testing.T) {
	t.Parallel()
	repoDir := t.TempDir()
	err := CloneRepo("https://github.com/i-zaitsev/url.git", repoDir, "main")
	assert.ErrVal(t, err).Nil().Fatal()
}

func TestGit_CloneAndCopy(t *testing.T) {
	t.Parallel()
	cloneDir := t.TempDir()
	copyDir := t.TempDir()

	assert.ErrVal(t, CloneRepo("https://github.com/i-zaitsev/url.git", cloneDir, "main")).Nil().Fatal()
	assert.ErrVal(t, CopyLocalDir(cloneDir, copyDir)).Nil().Fatal()

	if _, err := os.Stat(filepath.Join(cloneDir, ".git")); err != nil {
		t.Fatal("clone missing .git")
	}
	if _, err := os.Stat(filepath.Join(copyDir, ".git")); err == nil {
		t.Fatal("copy should not have .git")
	}

	for _, f := range []string{"go.mod", "url.go"} {
		src, err := os.ReadFile(filepath.Join(cloneDir, f))
		if err != nil {
			t.Fatalf("read clone/%s: %v", f, err)
		}
		dst, err := os.ReadFile(filepath.Join(copyDir, f))
		if err != nil {
			t.Fatalf("read copy/%s: %v", f, err)
		}
		if string(src) != string(dst) {
			t.Fatalf("%s content mismatch", f)
		}
	}
}

func TestGit_CloneRepo_missingRepo_fails(t *testing.T) {
	t.Parallel()
	err := CloneRepo("https://github.com/i-zaitsev/nonexistent-xxx.git", t.TempDir(), "main")
	assert.ErrVal(t, err).NotNil().Fatal()
}
