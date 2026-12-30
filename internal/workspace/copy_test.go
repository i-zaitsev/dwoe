// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

// tree returns the slash paths of all entries under dir, folders with a
// trailing slash.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, errRel := filepath.Rel(dir, path)
		if errRel != nil {
			return errRel
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			rel += "/"
		}
		paths = append(paths, rel)
		return nil
	})
	assert.ErrVal(t, err).Nil().Fatal()
	sort.Strings(paths)
	return paths
}

func TestCopyDir_filesAndFolders_keepContentAndPermissionBits(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	testutil.WriteFile(t, filepath.Join(src, "a.txt"), "a")
	testutil.WriteFile(t, filepath.Join(src, "sub", "deep", "b.sh"), "b")
	testutil.WriteFile(t, filepath.Join(src, "open.txt"), "o")
	testutil.MkdirAll(t, filepath.Join(src, "empty", "inner"))
	assert.ErrVal(t, os.Chmod(filepath.Join(src, "sub", "deep", "b.sh"), 0o750|fs.ModeSetuid)).Nil().Fatal()
	assert.ErrVal(t, os.Chmod(filepath.Join(src, "open.txt"), 0o666)).Nil().Fatal()
	dst := filepath.Join(t.TempDir(), "out")

	n, err := CopyDir(src, dst, CopyOpts{})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 3)
	assert.Eq(t, tree(t, dst), []string{
		"a.txt", "empty/", "empty/inner/", "open.txt", "sub/", "sub/deep/", "sub/deep/b.sh",
	})
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(dst, "sub", "deep", "b.sh")), "b")
	tests := []struct {
		path string
		want fs.FileMode
	}{
		{"sub/deep/b.sh", 0o750},
		{"open.txt", 0o666},
	}
	for _, tt := range tests {
		info, errStat := os.Stat(filepath.Join(dst, tt.path))
		assert.ErrVal(t, errStat).Nil().Fatal()
		assert.Eq(t, info.Mode(), tt.want)
	}
}

func TestCopyDir_links_areLeftOutAndNotFollowed(t *testing.T) {
	t.Parallel()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	testutil.WriteFile(t, outside, "secret")
	src := t.TempDir()
	testutil.WriteFile(t, filepath.Join(src, "file.txt"), "f")
	testutil.MkdirAll(t, filepath.Join(src, "dir"))
	links := map[string]string{
		"to-file":    "file.txt",
		"to-dir":     "dir",
		"dangling":   "missing",
		"to-outside": outside,
	}
	for name, target := range links {
		assert.ErrVal(t, os.Symlink(target, filepath.Join(src, name))).Nil().Fatal()
	}
	dst := filepath.Join(t.TempDir(), "out")

	n, err := CopyDir(src, dst, CopyOpts{})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	assert.Eq(t, tree(t, dst), []string{"dir/", "file.txt"})
}

func TestCopyDir_fifo_isLeftOutAtOnce(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	testutil.WriteFile(t, filepath.Join(src, "file.txt"), "f")
	assert.ErrVal(t, syscall.Mkfifo(filepath.Join(src, "pipe"), 0o644)).Nil().Fatal()
	dst := filepath.Join(t.TempDir(), "out")

	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	go func() {
		n, err := CopyDir(src, dst, CopyOpts{})
		done <- result{n, err}
	}()

	select {
	case res := <-done:
		assert.ErrVal(t, res.err).Nil().Fatal()
		assert.Eq(t, res.n, 1)
		assert.Eq(t, tree(t, dst), []string{"file.txt"})
	case <-time.After(10 * time.Second):
		t.Fatal("CopyDir blocked on a FIFO")
	}
}

func TestCopyDir_existingTargetFile_isAnErrorAndUnchanged(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	testutil.WriteFile(t, filepath.Join(src, "file.txt"), "new")
	dst := t.TempDir()
	testutil.WriteFile(t, filepath.Join(dst, "file.txt"), "mine")

	_, err := CopyDir(src, dst, CopyOpts{})

	assert.ErrVal(t, err).Is(fs.ErrExist).Fatal()
	assert.Eq(t, testutil.ReadFile(t, filepath.Join(dst, "file.txt")), "mine")
}

func TestCopyDir_unreadableFile_stopsTheCopy(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	testutil.WriteFile(t, filepath.Join(src, "a.txt"), "a")
	testutil.WriteFile(t, filepath.Join(src, "b.txt"), "b")
	testutil.WriteFile(t, filepath.Join(src, "c.txt"), "c")
	assert.ErrVal(t, os.Chmod(filepath.Join(src, "b.txt"), 0o000)).Nil().Fatal()
	dst := filepath.Join(t.TempDir(), "out")

	n, err := CopyDir(src, dst, CopyOpts{})

	assert.ErrVal(t, err).Is(fs.ErrPermission).Fatal()
	assert.Eq(t, n, 1)
	assert.Eq(t, tree(t, dst), []string{"a.txt"})
}

func TestCopyDir_ignore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		ignore []string
		files  []string
		want   []string
	}{
		{
			name:   "git_folder_top_and_nested",
			ignore: []string{".git"},
			files:  []string{".git/HEAD", "a.txt", "sub/.git/config", "sub/b.txt"},
			want:   []string{"a.txt", "sub/", "sub/b.txt"},
		},
		{
			name:   "git_file",
			ignore: []string{".git"},
			files:  []string{".git", "mod/.git", "mod/m.txt"},
			want:   []string{"mod/", "mod/m.txt"},
		},
		{
			name:   "top_level_folder_only",
			ignore: []string{"/build"},
			files:  []string{"build/out.bin", "build/x/y.o", "src/build/keep.txt"},
			want:   []string{"src/", "src/build/", "src/build/keep.txt"},
		},
		{
			name:   "dot_files_not_listed_are_copied",
			ignore: []string{".git"},
			files:  []string{".gitignore", ".github/workflows/ci.yml", ".env"},
			want: []string{
				".env", ".github/", ".github/workflows/", ".github/workflows/ci.yml", ".gitignore",
			},
		},
		{
			name:   "no_glob",
			ignore: []string{"*.txt"},
			files:  []string{"a.txt"},
			want:   []string{"a.txt"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := t.TempDir()
			for _, f := range tt.files {
				testutil.WriteFile(t, filepath.Join(src, filepath.FromSlash(f)), f)
			}
			dst := filepath.Join(t.TempDir(), "out")

			_, err := CopyDir(src, dst, CopyOpts{Ignore: tt.ignore})

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, tree(t, dst), tt.want)
		})
	}
}

func TestIgnored(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		rel     string
		pattern string
		want    bool
	}{
		{"name_at_top", ".git", ".git", true},
		{"name_nested", "a/b/.git", ".git", true},
		{"name_other", ".gitignore", ".git", false},
		{"root_path_top", "build", "/build", true},
		{"root_path_nested", "src/build", "/build", false},
		{"root_path_deep", "a/b", "/a/b", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Eq(t, ignored(tt.rel, []string{tt.pattern}), tt.want)
		})
	}
}
