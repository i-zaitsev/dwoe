// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rundir

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// Exit is the exit code that the sandbox wrote to the run directory.
type Exit struct {
	Code int
	// At is the time the sandbox wrote the exit code.
	At time.Time
}

// Exit returns the exit code written by the sandbox and the time it was
// written, or nil if there is none yet.
func (d Dir) Exit() *Exit {
	path := d.exitFile()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &Exit{Code: code, At: info.ModTime()}
}

// ClearExit removes the exit code of an earlier execution. A missing file is
// not an error.
func (d Dir) ClearExit() error {
	err := os.Remove(d.exitFile())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// exitFile returns the path of the exit code file.
func (d Dir) exitFile() string {
	return filepath.Join(d.Logs(), sandbox.ExitFile)
}
