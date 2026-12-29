// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// CloneRepo shallow-clones a git repository into a localPath at the given
// branch. It keeps the global git config of the user, for credentials and ssh
// settings, but not the variables that tie git to a repository.
func CloneRepo(repoURL, localPath, branch string) error {
	slog.Info("git: clone", "url", repoURL, "path", localPath, "branch", branch)
	if err := validateGitURL(repoURL); err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	_, err := gitOutputEnv(without(os.Environ(), repoEnv),
		"clone", "--template=", "--depth", "1", "--branch", branch, "--", repoURL, localPath)
	return err
}

// CloneLocal clones the local repository src into dst with its full history,
// at the HEAD of src, and removes the remote. It runs without the global git
// config of the user. It fails unless src is the root of a repository with at
// least one commit.
func CloneLocal(src, dst string) error {
	slog.Info("git: clone local", "src", src, "dst", dst)
	if err := checkLocalSource(src); err != nil {
		return err
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	if err = git("clone", "--quiet", "--no-local", "--template=", "--", abs, dst); err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	if err = git("-C", dst, "remote", "remove", "origin"); err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	return nil
}

// checkLocalSource returns an error unless src is the root of a git
// repository that has a commit.
func checkLocalSource(src string) error {
	prefix, err := gitOutput("-C", src, "rev-parse", "--show-prefix")
	if err != nil || prefix != "" {
		return fmt.Errorf("the source %s is not a git repository: dwoe clones its source.\n"+
			"Run git init and commit there, or start without a source.", src)
	}
	if err = git("-C", src, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return fmt.Errorf("the source %s has no commit yet: commit there first", src)
	}
	return nil
}

// Progress returns the HEAD of the repository in dir and the number of
// commits since base.
func Progress(dir, base string) (string, int, error) {
	head, err := gitOutput("-C", dir, "rev-parse", "HEAD")
	if err != nil {
		return "", 0, err
	}
	count, err := gitOutput("-C", dir, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return "", 0, err
	}
	return head, n, nil
}

// ErrNoStart is returned when the history of a workspace no longer contains
// its start commit.
var ErrNoStart = errors.New("the history no longer contains its start commit")

// ErrMerge is returned when the history of a workspace since its start commit
// has a merge commit, which a patch series cannot carry.
var ErrMerge = errors.New("the history has a merge commit: a patch series cannot carry it")

// ExportPatches writes the commits of repoDir since base as patch files into
// the new folder outDir, one file per commit, and returns their number. It
// fails if outDir exists. Without commits nothing is written. Uncommitted
// work is not exported.
func ExportPatches(repoDir, base, outDir string) (int, error) {
	slog.Info("git: export-patches", "repo", repoDir, "outDir", outDir)

	repo, head, err := mirror(repoDir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(repo) }()
	base, n, err := commitsSince(repo, base, head)
	if err != nil || n == 0 {
		return 0, wrapExport(err)
	}
	outDir, err = filepath.Abs(outDir)
	if err != nil {
		return 0, wrapExport(err)
	}
	if err = os.MkdirAll(filepath.Dir(outDir), 0o755); err != nil {
		return 0, wrapExport(err)
	}
	if err = os.Mkdir(outDir, 0o755); err != nil {
		return 0, wrapExport(err)
	}
	if err = git("-C", repo, "format-patch", "--no-signature", "-o", outDir, base+".."+head); err != nil {
		_ = os.RemoveAll(outDir)
		return 0, wrapExport(err)
	}
	return n, nil
}

// ExportMbox writes the commits of repoDir since base as the new mbox file
// and returns their number. It fails if file exists. Without commits nothing
// is written. Uncommitted work is not exported.
func ExportMbox(repoDir, base, file string) (int, error) {
	slog.Info("git: export-mbox", "repo", repoDir, "file", file)

	repo, head, err := mirror(repoDir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = os.RemoveAll(repo) }()
	base, n, err := commitsSince(repo, base, head)
	if err != nil || n == 0 {
		return 0, wrapExport(err)
	}
	if err = os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return 0, wrapExport(err)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, wrapExport(err)
	}
	err = runGit(gitEnv(os.Environ()), f, "-C", repo, "format-patch", "--no-signature", "--stdout", base+".."+head)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(file)
		return 0, wrapExport(err)
	}
	return n, nil
}

// commitsSince returns the resolved base and the number of commits of the
// mirror repo from base to head. An empty base means the root commit. It
// fails with [ErrNoStart] if base is not an ancestor of head, and with
// [ErrMerge] if there is a merge commit since base.
func commitsSince(repo, base, head string) (string, int, error) {
	base, err := baseOrRoot(repo, base, head)
	if err != nil {
		return "", 0, err
	}
	if git("-C", repo, "merge-base", "--is-ancestor", base, head) != nil {
		return "", 0, ErrNoStart
	}
	merges, err := gitOutput("-C", repo, "rev-list", "--count", "--min-parents=2", base+".."+head)
	if err != nil {
		return "", 0, err
	}
	if merges != "0" {
		return "", 0, ErrMerge
	}
	count, err := gitOutput("-C", repo, "rev-list", "--count", base+".."+head)
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return "", 0, err
	}
	return base, n, nil
}

// wrapExport adds the export context to err, if there is one.
func wrapExport(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("export: %w", err)
}

// baseOrRoot returns base, or the root commit of head in the repository repo
// when base is empty.
func baseOrRoot(repo, base, head string) (string, error) {
	if base != "" {
		return base, nil
	}
	roots, err := gitOutput("-C", repo, "rev-list", "--max-parents=0", head)
	if err != nil {
		return "", err
	}
	root, _, _ := strings.Cut(roots, "\n")
	return root, nil
}

// git runs git with args and returns its error.
func git(args ...string) error {
	_, err := gitOutput(args...)
	return err
}

// gitOutput runs git with args in the environment of [gitEnv] and returns
// what it prints to stdout, without surrounding whitespace. The error of a
// failed run includes all its output.
func gitOutput(args ...string) (string, error) {
	return gitOutputEnv(gitEnv(os.Environ()), args...)
}

// gitOutputEnv is gitOutput with the environment env.
func gitOutputEnv(env []string, args ...string) (string, error) {
	var stdout bytes.Buffer
	if err := runGit(env, &stdout, args...); err != nil {
		return "", fmt.Errorf("%w%s", err, stdout.String())
	}
	return strings.TrimSpace(stdout.String()), nil
}

// runGit runs git with args in the environment env and writes what it
// prints to stdout into stdout. The error of a failed run includes what it
// printed to stderr.
func runGit(env []string, stdout io.Writer, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Env = env
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %v: %w\n%s", args, err, stderr.String())
	}
	return nil
}

// repoEnv lists the variables that tie git to one repository: the list of
// git rev-parse --local-env-vars, and GIT_NAMESPACE.
var repoEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE", "GIT_GRAFT_FILE",
	"GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
	"GIT_SHALLOW_FILE", "GIT_COMMON_DIR", "GIT_NAMESPACE",
}

// fixedEnv is set for every git call except the clone of a URL: no global
// or system config, and no lazy fetch from a promisor remote.
var fixedEnv = []string{"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1"}

// gitEnv returns env without the variables that tie git to a repository,
// plus [fixedEnv].
func gitEnv(env []string) []string {
	drop := slices.Clone(repoEnv)
	for _, kv := range fixedEnv {
		key, _, _ := strings.Cut(kv, "=")
		drop = append(drop, key)
	}
	return append(without(env, drop), fixedEnv...)
}

// without returns env without the variables named in keys.
func without(env, keys []string) []string {
	out := make([]string, 0, len(env)+len(fixedEnv))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(keys, key) {
			out = append(out, kv)
		}
	}
	return out
}

// validateGitURL returns an error unless rawURL is an http, https or
// user@host:path URL. A value that git would read as an option is refused.
func validateGitURL(rawURL string) error {
	if strings.HasPrefix(rawURL, "-") {
		return fmt.Errorf("invalid git URL: %s", rawURL)
	}
	if strings.HasPrefix(rawURL, "https://") || strings.HasPrefix(rawURL, "http://") {
		return nil
	}
	if i := strings.Index(rawURL, "@"); i >= 0 && strings.Contains(rawURL[i:], ":") {
		return nil
	}
	return fmt.Errorf("invalid git URL: %s", rawURL)
}
