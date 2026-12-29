// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// CloneRepo shallow-clones a git repository into a localPath at the given branch.
func CloneRepo(repoURL, localPath, branch string) error {
	slog.Info("git: clone", "url", repoURL, "path", localPath, "branch", branch)
	if err := validateGitURL(repoURL); err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	return git("clone", "--template=", "--depth", "1", "--branch", branch, "--", repoURL, localPath)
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
	noGlobal := append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull)
	if _, err = gitOutputEnv(noGlobal, "clone", "--quiet", "--no-local", "--template=", "--", abs, dst); err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	if _, err = wsGit(dst, "remote", "remove", "origin"); err != nil {
		return fmt.Errorf("clone: %w", err)
	}
	return nil
}

// checkLocalSource returns an error unless src is the root of a git
// repository that has a commit.
func checkLocalSource(src string) error {
	prefix, err := wsGit(src, "rev-parse", "--show-prefix")
	if err != nil || prefix != "" {
		return fmt.Errorf("the source %s is not a git repository: dwoe clones its source.\n"+
			"Run git init and commit there, or start without a source.", src)
	}
	if _, err = wsGit(src, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return fmt.Errorf("the source %s has no commit yet: commit there first", src)
	}
	return nil
}

// Progress returns the HEAD of the repository in dir and the number of
// commits since base.
func Progress(dir, base string) (string, int, error) {
	head, err := wsGit(dir, "rev-parse", "HEAD")
	if err != nil {
		return "", 0, err
	}
	count, err := wsGit(dir, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return "", 0, err
	}
	return head, n, nil
}

// ExportPatches writes the commits of repoDir since base as patch files into
// outDir, one file per commit, and returns their number. Patch files of an
// earlier export are replaced. Without commits nothing is written, and
// uncommitted changes of tracked files are an error.
func ExportPatches(repoDir, base, outDir string) (int, error) {
	slog.Info("git: export-patches", "repo", repoDir, "outDir", outDir)

	base, n, err := commitsSince(repoDir, base)
	if err != nil || n == 0 {
		return 0, wrapExport(err)
	}
	outDir, err = filepath.Abs(outDir)
	if err != nil {
		return 0, wrapExport(err)
	}
	if err = os.MkdirAll(outDir, 0o755); err != nil {
		return 0, wrapExport(err)
	}
	stale, err := filepath.Glob(filepath.Join(outDir, "*.patch"))
	if err != nil {
		return 0, wrapExport(err)
	}
	for _, file := range stale {
		if err = os.Remove(file); err != nil {
			return 0, wrapExport(err)
		}
	}
	if _, err = wsGit(repoDir, "format-patch", base, "-o", outDir); err != nil {
		return 0, wrapExport(err)
	}
	return n, nil
}

// ExportMbox writes the commits of repoDir since base as one mbox file and
// returns their number. Without commits nothing is written, and uncommitted
// changes of tracked files are an error.
func ExportMbox(repoDir, base, file string) (int, error) {
	slog.Info("git: export-mbox", "repo", repoDir, "file", file)

	base, n, err := commitsSince(repoDir, base)
	if err != nil || n == 0 {
		return 0, wrapExport(err)
	}
	mbox, err := wsGit(repoDir, "format-patch", "--stdout", base)
	if err != nil {
		return 0, wrapExport(err)
	}
	if err = os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return 0, wrapExport(err)
	}
	if err = os.WriteFile(file, []byte(mbox+"\n"), 0o644); err != nil {
		return 0, wrapExport(err)
	}
	return n, nil
}

// commitsSince returns the resolved base and the number of commits of repoDir
// since it. An empty base means the root commit. With no commits, changed
// tracked files are an error: that work would be left behind silently.
func commitsSince(repoDir, base string) (string, int, error) {
	base, err := baseOrRoot(repoDir, base)
	if err != nil {
		return "", 0, err
	}
	count, err := wsGit(repoDir, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(count)
	if err != nil {
		return "", 0, err
	}
	if n > 0 {
		return base, n, nil
	}
	status, err := wsGit(repoDir, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return "", 0, err
	}
	if status != "" {
		return "", 0, fmt.Errorf("workspace has uncommitted changes:\n%s", status)
	}
	return base, 0, nil
}

// wrapExport adds the export context to err, if there is one.
func wrapExport(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("export: %w", err)
}

// baseOrRoot returns base, or the root commit of the repository in repoDir
// when base is empty.
func baseOrRoot(repoDir, base string) (string, error) {
	if base != "" {
		return base, nil
	}
	roots, err := wsGit(repoDir, "rev-list", "--max-parents=0", "HEAD")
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

// gitOutput runs git with args and returns what it prints to stdout, without
// surrounding whitespace. The error of a failed run includes all its output.
func gitOutput(args ...string) (string, error) {
	return gitOutputEnv(nil, args...)
}

// gitOutputEnv is gitOutput with the environment env. A nil env is the
// environment of dwoe.
func gitOutputEnv(env []string, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("git", args...)
	cmd.Env = env
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %v: %w\n%s%s", args, err, stdout.String(), stderr.String())
	}
	return strings.TrimSpace(stdout.String()), nil
}

// wsGit runs git with args in the workspace dir and returns its output. An
// agent may have written the git config of a workspace, so the hooks and the
// file system monitor that it names are not run.
func wsGit(dir string, args ...string) (string, error) {
	safe := []string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}
	return gitOutput(append(safe, args...)...)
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
