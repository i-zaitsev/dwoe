// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

// readers are the three functions that read what the agent did.
var readers = map[string]func(t *testing.T, dir, base string) error{
	"changes": func(t *testing.T, dir, base string) error {
		_, err := Changes(dir, base)
		return err
	},
	"patches": func(t *testing.T, dir, base string) error {
		_, err := ExportPatches(dir, base, filepath.Join(t.TempDir(), "series"))
		return err
	},
	"mbox": func(t *testing.T, dir, base string) error {
		_, err := ExportMbox(dir, base, filepath.Join(t.TempDir(), "series.mbox"))
		return err
	},
}

func TestMirror(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		prepare func(t *testing.T) (dir, base string)
	}{
		{"two_commits", func(t *testing.T) (string, string) {
			dir := initTestRepo(t, "Agent", "agent@test.dev")
			base := headOf(t, dir)
			addCommit(t, dir, "a.go", "package a", "Add a")
			addCommit(t, dir, "b.go", "package b", "Add b")
			return dir, base
		}},
		{"shallow", func(t *testing.T) (string, string) {
			src := initTestRepo(t, "Owner", "owner@test.dev")
			addCommit(t, src, "feature.go", "package main", "Add feature")
			dir := filepath.Join(t.TempDir(), "shallow")
			mustGit(t, "clone", "--quiet", "--depth", "1", "file://"+src, dir)
			mustGit(t, "-C", dir, "config", "user.name", "Agent")
			mustGit(t, "-C", dir, "config", "user.email", "agent@test.dev")
			base := headOf(t, dir)
			addCommit(t, dir, "a.go", "package a", "Add a")
			return dir, base
		}},
		{"no_commits", func(t *testing.T) (string, string) {
			dir := initTestRepo(t, "Agent", "agent@test.dev")
			return dir, headOf(t, dir)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir, base := tt.prepare(t)

			repo, head, err := mirror(dir)

			assert.ErrVal(t, err).Nil().Fatal()
			t.Cleanup(func() { _ = os.RemoveAll(repo) })
			assert.Eq(t, head, headOf(t, dir))
			want := gitLines(t, "-C", dir, "rev-list", base+"..HEAD")
			assert.Eq(t, gitLines(t, "-C", repo, "rev-list", base+".."+head), want)
			_, err = gitOutput("-C", repo, "merge-base", "--is-ancestor", base, head)
			assert.ErrVal(t, err).Nil()
		})
	}
}

func TestMirror_damagedRepository_fails(t *testing.T) {
	t.Parallel()

	dir := damagedRepo(t)

	_, _, err := mirror(dir)

	assert.ErrVal(t, err).Contains("cannot read the commits of the workspace")
}

// damagedRepo returns a repository with a commit whose blob is missing.
func damagedRepo(t *testing.T) string {
	t.Helper()
	dir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, dir, "b.txt", "agent work", "Add b")
	blob := headOf(t, dir)
	blob = gitLines(t, "-C", dir, "rev-parse", blob+":b.txt")[0]
	assert.ErrVal(t, os.Remove(filepath.Join(dir, ".git", "objects", blob[:2], blob[2:]))).Nil().Fatal()
	return dir
}

func TestReaders_leaveNoMirror(t *testing.T) {
	good := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, good, "a.go", "package a", "Add a")
	bad := damagedRepo(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	for name, read := range readers {
		assert.ErrVal(t, read(t, good, "")).Nil().Fatal()
		assert.ErrVal(t, read(t, bad, "")).NotNil()
		entries, err := os.ReadDir(tmp)
		assert.ErrVal(t, err).Nil().Fatal()
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		if len(names) != 0 {
			t.Fatalf("%s left %v in TMPDIR", name, names)
		}
	}
}

// filesUnder returns the paths of all files and folders under dir.
func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		paths = append(paths, path)
		return err
	})
	assert.ErrVal(t, err).Nil().Fatal()
	slices.Sort(paths)
	return paths
}

func TestReaders_doNotWriteIntoTheWorkspace(t *testing.T) {
	t.Parallel()

	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := initTestRepo(t, "Agent", "agent@test.dev")
			addCommit(t, dir, "a.go", "package a", "Add a")
			before := filesUnder(t, filepath.Join(dir, ".git"))

			assert.ErrVal(t, read(t, dir, "")).Nil().Fatal()

			assert.Eq(t, filesUnder(t, filepath.Join(dir, ".git")), before)
		})
	}
}

// plantedScript returns a script that creates the returned marker file.
func plantedScript(t *testing.T) (script, marker string) {
	t.Helper()
	marker = filepath.Join(t.TempDir(), "ran")
	script = filepath.Join(t.TempDir(), "planted.sh")
	testutil.WriteFile(t, script, "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
	assert.ErrVal(t, os.Chmod(script, 0o755)).Nil().Fatal()
	return script, marker
}

// signedCommit makes HEAD of dir a commit with a signature header.
func signedCommit(t *testing.T, dir string) {
	t.Helper()
	tree := gitLines(t, "-C", dir, "rev-parse", "HEAD^{tree}")[0]
	commit := "tree " + tree + "\nparent " + headOf(t, dir) + "\n" +
		"author a <a@b> 1700000000 +0000\ncommitter a <a@b> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n fake\n -----END PGP SIGNATURE-----\n\nsigned\n"
	file := filepath.Join(t.TempDir(), "commit")
	testutil.WriteFile(t, file, commit)
	hash := gitLines(t, "-C", dir, "hash-object", "-t", "commit", "-w", file)[0]
	mustGit(t, "-C", dir, "update-ref", "HEAD", hash)
}

// nestedRepo adds a nested repository with diff.external to the commits of dir.
func nestedRepo(t *testing.T, dir, script string) {
	t.Helper()
	sub := filepath.Join(dir, "sub")
	mustGit(t, "init", "--quiet", "--initial-branch", "main", sub)
	mustGit(t, "-C", sub, "config", "user.name", "Agent")
	mustGit(t, "-C", sub, "config", "user.email", "agent@test.dev")
	addCommit(t, sub, "f.txt", "one", "sub one")
	mustGit(t, "-C", sub, "config", "diff.external", script)
	mustGit(t, "-C", dir, "add", "sub")
	mustGit(t, "-C", dir, "commit", "--quiet", "-m", "Add a nested repository")
	addCommit(t, sub, "f.txt", "two", "sub two")
}

// promisor makes dir a partial clone of an ext:: remote that runs script,
// with the blob of the last commit missing.
func promisor(t *testing.T, dir, script string) {
	t.Helper()
	addCommit(t, dir, "b.txt", "agent work", "Add b")
	blob := gitLines(t, "-C", dir, "rev-parse", "HEAD:b.txt")[0]
	for _, kv := range [][2]string{
		{"core.repositoryformatversion", "1"},
		{"extensions.partialClone", "origin"},
		{"remote.origin.url", "ext::" + script},
		{"remote.origin.promisor", "true"},
		{"remote.origin.partialclonefilter", "blob:none"},
		{"protocol.ext.allow", "always"},
	} {
		mustGit(t, "-C", dir, "config", kv[0], kv[1])
	}
	assert.ErrVal(t, os.Remove(filepath.Join(dir, ".git", "objects", blob[:2], blob[2:]))).Nil().Fatal()
}

func TestReaders_plantedSettings_doNotRun(t *testing.T) {
	t.Parallel()

	all := []string{"changes", "patches", "mbox"}
	tests := []struct {
		name    string
		plant   func(t *testing.T, dir, script string)
		readers []string
		wantErr bool
	}{
		{"gpg_program", func(t *testing.T, dir, script string) {
			signedCommit(t, dir)
			mustGit(t, "-C", dir, "config", "log.showSignature", "true")
			mustGit(t, "-C", dir, "config", "gpg.program", script)
		}, []string{"changes"}, false},
		{"fsmonitor_and_hooks", func(t *testing.T, dir, script string) {
			hooks := t.TempDir()
			for _, hook := range []string{"post-checkout", "pre-commit", "post-index-change", "reference-transaction", "pre-auto-gc"} {
				data, err := os.ReadFile(script)
				assert.ErrVal(t, err).Nil().Fatal()
				testutil.WriteFile(t, filepath.Join(hooks, hook), string(data))
				assert.ErrVal(t, os.Chmod(filepath.Join(hooks, hook), 0o755)).Nil().Fatal()
			}
			mustGit(t, "-C", dir, "config", "core.fsmonitor", script)
			mustGit(t, "-C", dir, "config", "core.hooksPath", hooks)
		}, all, false},
		{"diff_external", func(t *testing.T, dir, script string) {
			mustGit(t, "-C", dir, "config", "diff.external", script)
		}, []string{"changes"}, false},
		{"nested_diff_external", func(t *testing.T, dir, script string) {
			nestedRepo(t, dir, script)
			mustGit(t, "-C", dir, "config", "diff.submodule", "diff")
		}, []string{"changes"}, false},
		{"pack_objects_hook", func(t *testing.T, dir, script string) {
			mustGit(t, "-C", dir, "config", "uploadpack.packObjectsHook", script)
		}, all, false},
		{"promisor_ext_url", promisor, all, true},
	}
	for _, tt := range tests {
		for _, reader := range tt.readers {
			t.Run(tt.name+"/"+reader, func(t *testing.T) {
				t.Parallel()
				dir := initTestRepo(t, "Agent", "agent@test.dev")
				base := headOf(t, dir)
				addCommit(t, dir, "a.go", "package a", "Add a")
				script, marker := plantedScript(t)
				tt.plant(t, dir, script)

				err := readers[reader](t, dir, base)

				if tt.wantErr {
					assert.ErrVal(t, err).Contains("cannot read the commits of the workspace")
				} else {
					assert.ErrVal(t, err).Nil()
				}
				assert.NoPathExists(t, marker)
			})
		}
	}
}

func TestExportPatches_plantedFormatKeys_areIgnored(t *testing.T) {
	t.Parallel()

	dir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, dir, "a.go", "package a", "Add a")
	signature := filepath.Join(t.TempDir(), "signature")
	testutil.WriteFile(t, signature, "PLANTED-SIGNATURE")
	mustGit(t, "-C", dir, "config", "format.signatureFile", signature)
	mustGit(t, "-C", dir, "config", "format.suffix", ".txt")
	mustGit(t, "-C", dir, "config", "format.coverLetter", "true")
	out := filepath.Join(t.TempDir(), "series")

	n, err := ExportPatches(dir, "", out)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, n, 1)
	entries, err := os.ReadDir(out)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, entries, 1)
	name := entries[0].Name()
	assert.True(t, strings.HasSuffix(name, ".patch"))
	assert.False(t, strings.Contains(name, "cover-letter"))
	data, err := os.ReadFile(filepath.Join(out, name))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.False(t, strings.Contains(string(data), "PLANTED-SIGNATURE"))
}

func TestReaders_globalConfig_isNotUsed(t *testing.T) {
	dir := initTestRepo(t, "Agent", "agent@test.dev")
	addCommit(t, dir, "a.go", "package a", "Add a")
	global := filepath.Join(t.TempDir(), "gitconfig")
	testutil.WriteFile(t, global, "[format]\n\tsignature = GLOBAL-SIGNATURE\n")
	out := filepath.Join(t.TempDir(), "series")
	file := filepath.Join(t.TempDir(), "series.mbox")
	t.Setenv("GIT_CONFIG_GLOBAL", global)

	_, err := ExportPatches(dir, "", out)
	assert.ErrVal(t, err).Nil().Fatal()
	_, err = ExportMbox(dir, "", file)
	assert.ErrVal(t, err).Nil().Fatal()

	patches, err := filepath.Glob(filepath.Join(out, "*.patch"))
	assert.ErrVal(t, err).Nil().Fatal()
	for _, path := range append(patches, file) {
		data, errRead := os.ReadFile(path)
		assert.ErrVal(t, errRead).Nil().Fatal()
		assert.False(t, strings.Contains(string(data), "GLOBAL-SIGNATURE"))
	}
}

func TestGit_gitDirInEnvironment_isNotUsed(t *testing.T) {
	other := initTestRepo(t, "Other", "other@test.dev")
	otherHead := headOf(t, other)
	otherFiles := filesUnder(t, filepath.Join(other, ".git"))
	src := initTestRepo(t, "Agent", "agent@test.dev")
	base := headOf(t, src)
	addCommit(t, src, "a.go", "package a", "Add a")
	srcHead := headOf(t, src)
	dst := filepath.Join(t.TempDir(), "child")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)

	err := CloneLocal(src, dst)
	assert.ErrVal(t, err).Nil().Fatal()
	info, err := Changes(dst, base)
	assert.ErrVal(t, err).Nil().Fatal()

	assert.Len(t, info.Commits, 1)
	assert.Eq(t, info.Commits[0].Message, "Add a")
	assert.Eq(t, headOf(t, dst), srcHead)
	assert.Eq(t, headOf(t, other), otherHead)
	assert.Eq(t, filesUnder(t, filepath.Join(other, ".git")), otherFiles)
}

func TestGitEnv(t *testing.T) {
	t.Parallel()

	fixed := []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1"}
	tests := []struct {
		name string
		env  []string
		want []string
	}{
		{"empty", nil, fixed},
		{"keeps_others", []string{"HOME=/home/a", "GIT_TRACE=1"}, append([]string{"HOME=/home/a", "GIT_TRACE=1"}, fixed...)},
		{"drops_repository_vars", []string{
			"GIT_DIR=/x", "GIT_WORK_TREE=/y", "GIT_INDEX_FILE=/i", "GIT_OBJECT_DIRECTORY=/o",
			"GIT_ALTERNATE_OBJECT_DIRECTORIES=/a", "GIT_COMMON_DIR=/c", "GIT_CONFIG=/f",
			"GIT_CONFIG_PARAMETERS='a.b'='c'", "GIT_CONFIG_COUNT=1", "GIT_NAMESPACE=n", "GIT_PREFIX=p",
			"PATH=/bin",
		}, append([]string{"PATH=/bin"}, fixed...)},
		{"replaces_fixed", []string{"GIT_CONFIG_GLOBAL=/home/a/.gitconfig", "GIT_CONFIG_NOSYSTEM=0"}, fixed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Eq(t, gitEnv(tt.env), tt.want)
		})
	}
}
