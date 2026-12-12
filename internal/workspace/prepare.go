// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
)

// baselineMessage, fallbackName and fallbackEmail are the message and the
// fallback author of the baseline commit.
const (
	baselineMessage = "Initial commit"
	fallbackName    = "dwoe"
	fallbackEmail   = "dwoe@localhost"
)

// Source describes where the files of a workspace come from.
type Source struct {
	Dir    string
	Repo   string
	Branch string
	// Files are extra files written into the workspace before the baseline commit,
	// keyed by name.
	Files map[string][]byte
}

// Author is the identity of the baseline commit.
type Author struct {
	Name  string
	Email string
}

// Prepare fills dir with the files of src: a copy of the local directory or a
// clone of the repository, plus the extra files. It commits them as a baseline
// with the given author and returns that commit, the base revision of the
// workspace.
func Prepare(src Source, dir string, author Author) (string, error) {
	switch {
	case src.Dir != "":
		if err := CopyLocalDir(src.Dir, dir); err != nil {
			return "", fmt.Errorf("copy source: %w", err)
		}
	case src.Repo != "":
		if err := CloneRepo(src.Repo, dir, src.Branch); err != nil {
			return "", fmt.Errorf("clone source: %w", err)
		}
	}
	return baseline(dir, src.Files, author)
}

// baseline writes files into dir and commits the result. A directory that is
// not a repository yet is initialized without the hooks of a git template, and
// a repository with nothing to commit is left as it is. It returns the HEAD
// commit.
func baseline(dir string, files map[string][]byte, author Author) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("baseline: %w", err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return "", fmt.Errorf("baseline: %w", err)
		}
	}

	_, errStat := os.Stat(filepath.Join(dir, ".git"))
	fresh := errStat != nil
	if fresh {
		if err := git("init", dir, "--template=", "--initial-branch", "main", "--quiet"); err != nil {
			return "", fmt.Errorf("baseline: %w", err)
		}
	}

	status, err := wsGit(dir, "status", "--porcelain")
	if err != nil {
		return "", fmt.Errorf("baseline: %w", err)
	}
	if fresh || status != "" {
		if err = commitAll(dir, author); err != nil {
			return "", fmt.Errorf("baseline: %w", err)
		}
	}

	return wsGit(dir, "rev-parse", "HEAD")
}

// commitAll commits every file in dir as author, unsigned and without running
// hooks. A fallback identity is used for an empty name or email.
func commitAll(dir string, author Author) error {
	if author.Name == "" {
		author.Name = fallbackName
	}
	if author.Email == "" {
		author.Email = fallbackEmail
	}
	if _, err := wsGit(dir, "add", "."); err != nil {
		return err
	}
	_, err := wsGit(dir,
		"-c", "user.name="+author.Name,
		"-c", "user.email="+author.Email,
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "-m", baselineMessage,
	)
	return err
}
