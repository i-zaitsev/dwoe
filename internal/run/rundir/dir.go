// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package rundir describes the layout and files of a run directory: the
// workspace, the logs, the exit code, the task snapshot and the done marker.
package rundir

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir is the path of a run directory.
type Dir string

// Work returns the directory of the workspace files.
func (d Dir) Work() string {
	return filepath.Join(string(d), "workspace")
}

// TaskFile returns the path of the task file name: a prompt or spec file that
// is given to the agent outside the workspace.
func (d Dir) TaskFile(name string) string {
	return filepath.Join(string(d), "task", name)
}

// Logs returns the directory where the sandbox writes its log and exit code.
func (d Dir) Logs() string {
	return filepath.Join(string(d), "logs", "agent")
}

// Init creates the run directory with its subdirectories.
func (d Dir) Init() error {
	for _, sub := range []string{
		"workspace",
		filepath.Join("logs", "agent"),
		filepath.Join("logs", "proxy"),
		".docker",
	} {
		if err := os.MkdirAll(filepath.Join(string(d), sub), 0o755); err != nil {
			return fmt.Errorf("subdir %s: %w", sub, err)
		}
	}
	return nil
}

// Remove deletes the run directory with everything in it.
func (d Dir) Remove() error {
	return os.RemoveAll(string(d))
}
