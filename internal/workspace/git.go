// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// CopyLocalDir copies all files from src to dst except .git.
func CopyLocalDir(src, dst string) error {
	return copyTree(src, dst, ".git")
}

// CopyTree copies all files from src to dst, including .git.
func CopyTree(src, dst string) error {
	return copyTree(src, dst)
}

// copyTree copies the files of src to dst, skipping entries whose base name is
// in excludes.
func copyTree(src, dst string, excludes ...string) error {
	slog.Info("git: copy", "src", src, "dst", dst, "excludes", excludes)
	files, err := walkDir(src, excludes...)
	if err != nil {
		return fmt.Errorf("copy: %w", err)
	}
	var errs []error
	for _, rel := range files {
		errs = append(errs, func() error {
			srcFile := filepath.Join(src, rel)

			dstFile := filepath.Join(dst, rel)
			if errDir := os.MkdirAll(filepath.Dir(dstFile), 0o755); errDir != nil {
				return fmt.Errorf("copy: mkdir: %w", errDir)
			}
			info, errStat := os.Stat(srcFile)
			if errStat != nil {
				return fmt.Errorf("copy: stat: %w", errStat)
			}
			fIn, errIn := os.Open(srcFile)
			if errIn != nil {
				return fmt.Errorf("copy: open: %w", errIn)
			}
			defer func() {
				_ = fIn.Close()
			}()
			fOut, errOut := os.OpenFile(dstFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
			if errOut != nil {
				return fmt.Errorf("copy: open: %w", errOut)
			}
			if _, errCopy := io.Copy(fOut, fIn); errCopy != nil {
				defer func() {
					_ = fOut.Close()
				}()
				return fmt.Errorf("copy: %s -> %s: %w", srcFile, dstFile, errCopy)
			}
			return fOut.Close()
		}())
	}
	return errors.Join(errs...)
}

// InitRepo initializes a new git repository with the given identity.
func InitRepo(repoPath, userName, userEmail string) error {
	slog.Info("git: init", "path", repoPath)
	if userName == "" || userEmail == "" {
		return fmt.Errorf("init: username and email cannot be empty")
	}
	commands := [][]string{
		{"init", repoPath, "--initial-branch", "main", "--quiet"},
		{"-C", repoPath, "config", "user.name", userName},
		{"-C", repoPath, "config", "user.email", userEmail},
	}
	for _, cmd := range commands {
		if err := git(cmd...); err != nil {
			return fmt.Errorf("init: %w", err)
		}
	}
	return nil
}

// EnsureRepoReady initializes and commits all files if no .git directory exists.
func EnsureRepoReady(repoPath, userName, userEmail string) error {
	slog.Info("git: ensure-repo-ready", "path", repoPath)
	gitDir := filepath.Join(repoPath, ".git")
	if _, err := os.Stat(gitDir); err == nil {
		return nil
	}
	if err := InitRepo(repoPath, userName, userEmail); err != nil {
		return err
	}
	if err := git("-C", repoPath, "add", "."); err != nil {
		return fmt.Errorf("ensure repo: add: %w", err)
	}
	return git("-C", repoPath, "commit", "-m", "initial", "--allow-empty")
}

// MergeBranches merges the given branches into the current branch of repoPath.
func MergeBranches(repoPath string, branches []string, message string) error {
	if len(branches) == 0 {
		return nil
	}
	slog.Info("git: merge", "repo", repoPath, "branches", branches)
	args := append([]string{"-C", repoPath, "merge"}, branches...)
	args = append(args, "-m", message)
	return git(args...)
}

// Collect applies workspace commits as patches onto a new branch in targetRepo.
// The patches are applied in a temporary worktree, so the checkout of targetRepo stays as is.
func Collect(workspaceDir, base, targetRepo, branch string) (n int, err error) {
	slog.Info("git: collect", "workspace", workspaceDir, "repo", targetRepo, "branch", branch)

	tmpDir, err := os.MkdirTemp("", "dwoe-patches-*")
	if err != nil {
		return 0, fmt.Errorf("collect: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	patches, err := formatPatches(workspaceDir, base, tmpDir)
	if err != nil {
		return 0, fmt.Errorf("collect: %w", err)
	}
	if len(patches) == 0 {
		status, err := wsGit(workspaceDir, "status", "--porcelain", "--untracked-files=no")
		if err != nil {
			return 0, fmt.Errorf("collect: %w", err)
		}
		if status != "" {
			return 0, fmt.Errorf("collect: workspace has uncommitted changes:\n%s", status)
		}
		return 0, nil
	}

	if git("-C", targetRepo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch) == nil {
		return 0, fmt.Errorf("collect: branch %q already exists", branch)
	}

	wtDir, err := os.MkdirTemp("", "dwoe-wt-*")
	if err != nil {
		return 0, fmt.Errorf("collect: %w", err)
	}
	defer os.RemoveAll(wtDir)

	if err := git("-C", targetRepo, "worktree", "add", "-b", branch, wtDir, "HEAD"); err != nil {
		return 0, fmt.Errorf("collect: %w", err)
	}
	defer func() {
		_ = git("-C", targetRepo, "worktree", "remove", "--force", wtDir)
		if err != nil {
			_ = git("-C", targetRepo, "branch", "-D", branch)
		}
	}()

	args := append([]string{"-C", wtDir, "am", "--3way"}, patches...)
	if err := git(args...); err != nil {
		_ = git("-C", wtDir, "am", "--abort")
		return 0, fmt.Errorf("collect: %w", err)
	}

	return len(patches), nil
}

// ExportPatches writes git format-patch files from repoDir into outDir.
func ExportPatches(repoDir, base, outDir string) (int, error) {
	slog.Info("git: export-patches", "repo", repoDir, "outDir", outDir)

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return 0, fmt.Errorf("export-patches: %w", err)
	}

	patches, err := formatPatches(repoDir, base, outDir)
	if err != nil {
		return 0, fmt.Errorf("export-patches: %w", err)
	}
	return len(patches), nil
}

// formatPatches writes the commits of repoDir since base as patch files into
// outDir and returns their paths. An empty base means the root commit.
func formatPatches(repoDir, base, outDir string) ([]string, error) {
	base, err := baseOrRoot(repoDir, base)
	if err != nil {
		return nil, err
	}
	if _, err := wsGit(repoDir, "format-patch", base, "-o", outDir); err != nil {
		return nil, err
	}
	return filepath.Glob(filepath.Join(outDir, "*.patch"))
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

// gitOutput runs git with args and returns its output without surrounding
// whitespace. The error of a failed run includes the output.
func gitOutput(args ...string) (string, error) {
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out)), nil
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

// walkDir returns the non-directory entries under root, relative to root,
// skipping entries whose base name is in excludes. It fails if root is not a
// directory.
func walkDir(root string, excludes ...string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", root)
	}
	var files []string
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		name := filepath.Base(rel)
		if d.IsDir() {
			if slices.Contains(excludes, name) {
				return filepath.SkipDir
			}
			return nil
		}
		if slices.Contains(excludes, name) {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	return files, err
}
