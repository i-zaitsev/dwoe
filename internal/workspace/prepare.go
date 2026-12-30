// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
	"os"
)

// startMessage, fallbackName and fallbackEmail are the message and the
// fallback author of the empty start commit of a workspace without a source.
const (
	startMessage  = "Initial commit"
	fallbackName  = "dwoe"
	fallbackEmail = "dwoe@localhost"
)

// Source describes where the files of a workspace come from.
type Source struct {
	Dir    string
	Repo   string
	Branch string
}

// Author is the identity of the empty start commit.
type Author struct {
	Name  string
	Email string
}

// Prepare makes dir a clone of src: of the local repository or of the
// repository at the URL. Without a source, dir becomes a new repository with
// one empty commit by author. It returns the HEAD of dir, the base revision of
// the workspace.
func Prepare(src Source, dir string, author Author) (string, error) {
	var err error
	switch {
	case src.Dir != "":
		err = CloneLocal(src.Dir, dir)
	case src.Repo != "":
		err = CloneRepo(src.Repo, dir, src.Branch)
	default:
		err = initEmpty(dir, author)
	}
	if err != nil {
		return "", err
	}
	return gitOutput("-C", dir, "rev-parse", "HEAD")
}

// initEmpty makes dir a new repository, without the hooks of a git template,
// with one empty commit as author, unsigned and without running hooks. A
// fallback identity is used for an empty name or email.
func initEmpty(dir string, author Author) error {
	if author.Name == "" {
		author.Name = fallbackName
	}
	if author.Email == "" {
		author.Email = fallbackEmail
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("init: %w", err)
	}
	if err := git("init", dir, "--template=", "--initial-branch", "main", "--quiet"); err != nil {
		return fmt.Errorf("init: %w", err)
	}
	err := git("-C", dir,
		"-c", "user.name="+author.Name,
		"-c", "user.email="+author.Email,
		"-c", "commit.gpgsign=false",
		"commit", "--quiet", "--allow-empty", "-m", startMessage,
	)
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	return nil
}
