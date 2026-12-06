// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rundir

import (
	"os"
	"path/filepath"

	"github.com/i-zaitsev/dwoe/internal/task"
	"gopkg.in/yaml.v3"
)

const taskFile = "config.yaml"

// SaveTask writes the task to the run directory.
func (d Dir) SaveTask(cfg *task.Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(string(d), taskFile), data, 0o644)
}

// LoadTask returns the task saved in the run directory, with defaults filled
// in.
func (d Dir) LoadTask() (*task.Config, error) {
	data, err := os.ReadFile(filepath.Join(string(d), taskFile))
	if err != nil {
		return nil, err
	}
	var cfg task.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return task.NewFrom(&cfg, task.NewGlobal()), nil
}
