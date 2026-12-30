// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rundir

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/i-zaitsev/dwoe/internal/task"
	"gopkg.in/yaml.v3"
)

const doneFile = ".dwoe-done"

// DoneFile returns the path of the marker that records the finished task.
func (d Dir) DoneFile() string {
	return filepath.Join(string(d), doneFile)
}

// MarkDone writes the done marker for the task.
func (d Dir) MarkDone(cfg *task.Config) error {
	hash, err := taskHash(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(d.DoneFile(), []byte(hash), 0o644)
}

// Done reports whether the done marker was written for the same task. The task
// name and the continuation policy do not count as differences.
func (d Dir) Done(cfg *task.Config) bool {
	data, err := os.ReadFile(d.DoneFile())
	if err != nil {
		return false
	}
	marked := strings.TrimSpace(string(data))
	if marked == "" {
		return false
	}
	hash, err := taskHash(cfg)
	if err != nil {
		return false
	}
	return marked == hash
}

// taskHash ignores the task name and the continuation policy: the same work
// under another name, or resumed, is still the same work.
func taskHash(cfg *task.Config) (string, error) {
	cp := *cfg
	cp.Name = ""
	cp.ContinuePolicy = task.ContinuePolicyDefault

	data, err := yaml.Marshal(&cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
