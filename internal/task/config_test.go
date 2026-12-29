// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package task

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/pkg/assert"
)

func TestMain(m *testing.M) {
	provider.RegisterDefaultProviders()
	os.Exit(m.Run())
}

func TestSource_Validate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		source  Source
		wantErr string
	}{
		{
			name:    "valid repo source",
			source:  Source{Repo: "example/repo", Branch: "main"},
			wantErr: "",
		},
		{
			name:    "valid local path source",
			source:  Source{LocalPath: "/path/to/local"},
			wantErr: "",
		},
		{
			name:    "valid empty source",
			source:  Source{Empty: true},
			wantErr: "",
		},
		{
			name:    "empty source with prompt and spec files",
			source:  Source{Empty: true, PromptFile: "/p.md", SpecFile: "/s.md"},
			wantErr: "",
		},
		{
			name:    "missing source",
			source:  Source{},
			wantErr: "give one of repo, local_path or empty: true",
		},
		{
			name:    "both repo and local path",
			source:  Source{Repo: "example/repo", LocalPath: "/path/to/local", Branch: "main"},
			wantErr: "give one of repo, local_path or empty: true",
		},
		{
			name:    "empty with repo",
			source:  Source{Empty: true, Repo: "example/repo", Branch: "main"},
			wantErr: "give one of repo, local_path or empty: true",
		},
		{
			name:    "empty with local path",
			source:  Source{Empty: true, LocalPath: "/path/to/local"},
			wantErr: "give one of repo, local_path or empty: true",
		},
		{
			name:    "repo without branch",
			source:  Source{Repo: "example/repo"},
			wantErr: "repo branch is not provided",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, tt.source.Validate(), tt.wantErr)
		})
	}
}

func TestConfig_Validate(t *testing.T) {
	t.Parallel()

	build := func(mutate func(*Config)) *Config {
		cfg := &Config{
			Name:      "test",
			Source:    Source{Repo: "example/repo", Branch: "main"},
			Agent:     &Agent{Provider: provider.Lookup(provider.DefaultModelProvider)},
			Resources: NewResources(),
			Git:       &GitUser{},
		}
		if mutate != nil {
			mutate(cfg)
		}
		return cfg
	}

	tests := []struct {
		name    string
		task    *Config
		wantErr string
	}{
		{
			"valid task",
			build(nil),
			"",
		},
		{
			"empty name allowed",
			build(func(t *Config) { t.Name = "" }),
			"",
		},
		{
			"invalid source propagates",
			build(func(t *Config) { t.Source = Source{} }),
			"give one of repo, local_path or empty: true",
		},
		{
			"missing agent",
			build(func(t *Config) { t.Agent = nil }),
			"agent is not configured",
		},
		{
			"missing resources",
			build(func(t *Config) { t.Resources = nil }),
			"resources are not configured",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkErr(t, tt.task.Validate(), tt.wantErr)
		})
	}
}

func TestWithFallbackSourceDir(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		source   Source
		dir      string
		wantPath string
	}{
		{"sets_when_empty", Source{}, "/fallback", "/fallback"},
		{"noop_when_local_path_set", Source{LocalPath: "/existing"}, "/fallback", "/existing"},
		{"noop_when_repo_set", Source{Repo: "org/repo", Branch: "main"}, "/fallback", ""},
		{"noop_when_dir_empty", Source{}, "", ""},
		{"noop_when_empty_set", Source{Empty: true}, "/fallback", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := New("test", func(cfg *Config) { cfg.Source = tt.source }, WithFallbackSourceDir(tt.dir))
			assert.Eq(t, cfg.Source.LocalPath, tt.wantPath)
			assert.Eq(t, cfg.Source.Empty, tt.source.Empty)
		})
	}
}

func TestWithDefaults(t *testing.T) {
	t.Parallel()

	cfg := New("test", WithDefaults())

	assert.Eq(t, cfg.Agent.MaxTurns, DefaultMaxTurns)
	assert.Eq(t, cfg.Resources.CPU, DefaultCPUs)
	assert.Eq(t, cfg.Resources.Memory, DefaultMemory)
	assert.Eq(t, cfg.Agent.Image, DefaultImage)
	assert.Eq(t, len(cfg.Agent.Permissions), len(DefaultPermissions))
}

func TestWithModel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		fileModel string
		flagModel string
		want      string
	}{
		{"flag overrides file", "file-model", "flag-model", "flag-model"},
		{"empty flag keeps file", "file-model", "", "file-model"},
		{"flag used when file empty", "", "flag-model", "flag-model"},
		{"both empty fall back to provider", "", "", provider.DefaultAnthropicModel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := New("test", func(cfg *Config) {
				cfg.Agent = &Agent{Provider: provider.Provider{Model: tt.fileModel}}
			}, WithModel(tt.flagModel), WithDefaults())

			assert.Eq(t, cfg.Agent.Provider.Model, tt.want)
		})
	}
}

func TestWithDefaults_LanguageImage(t *testing.T) {
	t.Parallel()

	cfg := New("test", func(cfg *Config) { cfg.Agent = &Agent{Language: "go"} }, WithDefaults())

	assert.Eq(t, cfg.Agent.Image, "dwoe-agent:go")
}

func TestWithDefaults_ExplicitPermissions(t *testing.T) {
	t.Parallel()

	custom := []string{"Bash(go:*)"}
	cfg := New("test", func(cfg *Config) { cfg.Agent = &Agent{Permissions: custom} }, WithDefaults())

	if len(cfg.Agent.Permissions) != 1 || cfg.Agent.Permissions[0] != "Bash(go:*)" {
		t.Errorf("explicit permissions should not be overridden, got %v", cfg.Agent.Permissions)
	}
}

func TestConfig_ResolvePaths(t *testing.T) {
	t.Parallel()

	cfg := &Config{}
	cfg.Source.SpecFile = "spec.md"
	cfg.Source.PromptFile = "prompt.txt"
	testDir := t.TempDir()

	cfg.ResolvePaths(testDir)

	for _, tc := range []struct {
		want, got string
	}{
		{filepath.Join(testDir, "spec.md"), cfg.Source.SpecFile},
		{filepath.Join(testDir, "prompt.txt"), cfg.Source.PromptFile},
	} {
		assert.Eq(t, tc.want, tc.got)
	}
}

func TestConfig_PolicyRequiresNew(t *testing.T) {
	t.Parallel()
	tests := []struct {
		policy ContinuePolicy
		want   bool
	}{
		{ContinuePolicyDefault, true},
		{ContinuePolicyRestart, true},
		{ContinuePolicyResume, false},
	}
	for _, tt := range tests {
		cfg := &Config{ContinuePolicy: tt.policy}
		assert.Eq(t, cfg.PolicyRequiresNew(), tt.want)
	}
}

func checkErr(t *testing.T, err error, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
	} else {
		if err == nil {
			t.Errorf("expected error %q, got nil", wantErr)
		} else if err.Error() != wantErr {
			t.Errorf("expected error %q, got %q", wantErr, err.Error())
		}
	}
}
