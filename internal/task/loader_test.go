// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package task

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/i-zaitsev/pkg/assert"
)

func TestLoad(t *testing.T) {
	cfg, err := Load("testdata/task_valid.yaml", NewGlobal())
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, cfg.Resources.CPU, DefaultCPUs)
	assert.Eq(t, cfg.Resources.Memory, "16G")
}

func TestLoadGlobal(t *testing.T) {
	cfg, err := LoadGlobal("testdata/global")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, cfg.Resources.CPU, "16")
}

func TestLoadGlobal_MissingFileReturnsDefaults(t *testing.T) {
	cfg, err := LoadGlobal(t.TempDir())
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, cfg.Agent.MaxTurns, DefaultMaxTurns)
	assert.Eq(t, cfg.Resources.CPU, DefaultCPUs)
	assert.Eq(t, cfg.Resources.Memory, DefaultMemory)
}

func TestLoad_InheritsGlobalSections(t *testing.T) {
	global, err := LoadGlobal("testdata/global")
	assert.ErrVal(t, err).Nil().Fatal()

	cfg, err := Load("testdata/task_valid.yaml", global)
	assert.ErrVal(t, err).Nil().Fatal()

	// The task provides agent and resources, so those win. It omits git and proxy,
	// which are inherited as whole sections from global. The default provider's
	// domains are added to the proxy allowlist.
	assert.Eq(t, cfg.Agent.MaxTurns, 9999)
	assert.Eq(t, cfg.Resources.Memory, "16G")
	assert.Eq(t, cfg.Git.Name, "Global User")
	assert.Eq(t, cfg.Git.Email, "global@test.com")
	assert.Eq(t, cfg.Network.Proxy.Port, 3128)
	assert.Eq(t, slices.Contains(cfg.Network.Proxy.AllowList, ".anthropic.com"), true)
}

func TestLoadAllowListFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "allowlist.txt")
	content := "example.com\n# comment\n\n  *.go.dev  \nnpmjs.org\n"
	assert.ErrVal(t, os.WriteFile(path, []byte(content), 0o644)).Nil().Fatal()

	got, err := loadAllowListFile(path)
	assert.ErrVal(t, err).Nil().Fatal()
	want := []string{"example.com", "*.go.dev", "npmjs.org"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want, +got):\n%s", diff)
	}
}

func TestSaveGlobal(t *testing.T) {
	tmpDir := t.TempDir()
	var config Global
	config.Agent.Provider.Model = "test_model"
	assert.ErrVal(t, SaveGlobal(tmpDir, &config)).Nil().Fatal()
}

func TestInitGlobal_CreatesFile(t *testing.T) {
	dir := t.TempDir()

	path, err := InitGlobal(dir)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, path, filepath.Join(dir, "config.yaml"))

	cfg, errLoad := LoadGlobal(dir)
	assert.ErrVal(t, errLoad).Nil().Fatal()
	assert.Eq(t, cfg.Agent.MaxTurns, DefaultMaxTurns)
	assert.Eq(t, cfg.Resources.CPU, DefaultCPUs)
}

func TestInitGlobal_ExistingFile(t *testing.T) {
	dir := t.TempDir()
	original := &Global{}
	original.Agent.Provider.Model = "custom-model"
	assert.ErrVal(t, SaveGlobal(dir, original)).Nil().Fatal()

	path, err := InitGlobal(dir)
	assert.ErrVal(t, err).Is(ErrConfigExists).Fatal()
	assert.Eq(t, path, filepath.Join(dir, "config.yaml"))

	cfg, errLoad := LoadGlobal(dir)
	assert.ErrVal(t, errLoad).Nil().Fatal()
	assert.Eq(t, cfg.Agent.Provider.Model, "custom-model")
}

func TestInitGlobal_PopulatesGitIdentity(t *testing.T) {
	dir := t.TempDir()

	_, err := InitGlobal(dir)
	assert.ErrVal(t, err).Nil().Fatal()

	cfg, errLoad := LoadGlobal(dir)
	assert.ErrVal(t, errLoad).Nil().Fatal()

	name, email := gitGlobalIdentity()
	assert.Eq(t, cfg.Git.Name, name)
	assert.Eq(t, cfg.Git.Email, email)
}

func TestLoad_sourceForms(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		yaml      string
		sourceDir string
		wantEmpty bool
		wantErr   string
	}{
		{"empty", "source:\n  empty: true\n", "", true, ""},
		{"empty_ignores_sourcedir", "source:\n  empty: true\n", "/fallback", true, ""},
		{"empty_with_prompt_file", "source:\n  empty: true\n  prompt_file: p.md\n", "", true, ""},
		{"no_source_section", "name: job\n", "", false, "give one of repo, local_path or empty: true"},
		{"misspelled_local_path", "source:\n  localpath: ./repo\n", "", false, "give one of repo, local_path or empty: true"},
		{"empty_and_local_path", "source:\n  empty: true\n  local_path: ./repo\n", "", true, "give one of repo, local_path or empty: true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "task.yaml")
			assert.ErrVal(t, os.WriteFile(path, []byte(tt.yaml), 0o644)).Nil().Fatal()

			cfg, err := Load(path, NewGlobal(), WithFallbackSourceDir(tt.sourceDir))

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, cfg.Source.Empty, tt.wantEmpty)
			if tt.sourceDir != "" {
				assert.Eq(t, cfg.Source.LocalPath, "")
			}
			checkErr(t, cfg.Validate(), tt.wantErr)
		})
	}
}
