// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
)

// mirror fetches the commits of the workspace in dir into a new bare
// repository that dwoe owns. It returns the repository and the fetched
// head. The caller removes the repository.
func mirror(dir string) (repo, head string, err error) {
	src, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("mirror: %w", err)
	}
	tmp, err := os.MkdirTemp("", "dwoe-mirror-")
	if err != nil {
		return "", "", fmt.Errorf("mirror: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err = git("init", "--quiet", "--bare", "--template=", tmp); err != nil {
		return "", "", fmt.Errorf("mirror: %w", err)
	}
	if err = git("-C", tmp, "fetch", "--quiet", "--no-tags", "--update-shallow", "--", src, "HEAD"); err != nil {
		return "", "", &ReadError{Err: err}
	}
	head, err = gitOutput("-C", tmp, "rev-parse", "--verify", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("mirror: %w", err)
	}
	return tmp, head, nil
}

// ReadError is returned when the commits of a workspace cannot be fetched.
// Err is what git said.
type ReadError struct {
	Err error
}

func (e *ReadError) Error() string {
	return "cannot read the commits of the workspace: " + e.Err.Error()
}

func (e *ReadError) Unwrap() error { return e.Err }
