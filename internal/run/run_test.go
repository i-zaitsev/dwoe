// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"testing"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

const settingsPath = "/home/agent/.claude/settings.json"

func noEnv(string) string { return "" }

func newRun(opts ...task.Opt) *Run {
	build := append([]task.Opt{}, opts...)
	build = append(build, task.WithGlobals(task.NewGlobal()), task.WithDefaults())
	return &Run{
		Record: &Record{
			ID:       "0efff993-f2b2-4fd2-8788-0fa819e034b3",
			Name:     "ws-name",
			BasePath: "/data/workspaces/0efff993",
		},
		Task: task.New("ws-name", build...),
	}
}

func noProxy(cfg *task.Config) { cfg.NoProxy = true }

func TestRun_SandboxSpec(t *testing.T) {
	t.Parallel()

	r := newRun(noProxy, func(cfg *task.Config) {
		cfg.Agent = &task.Agent{
			Provider:   provider.Provider{Model: "best-model"},
			Image:      "custom:v1",
			MaxTurns:   50,
			TaskPrompt: "do the thing",
		}
		cfg.Resources = &task.Resources{CPU: "2", Memory: "4G"}
		cfg.Git = &task.GitUser{Name: "dev", Email: "dev@example.com"}
	})

	spec, err := r.SandboxSpec(noEnv)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, spec.Name, "ws-name-0efff993")
	assert.Eq(t, spec.Image, "custom:v1")
	assert.Eq(t, spec.WorkDir, "/data/workspaces/0efff993/workspace")
	assert.Eq(t, spec.LogDir, "/data/workspaces/0efff993/logs/agent")
	assert.Eq(t, spec.Scratch, "/data/workspaces/0efff993")
	assert.Eq(t, spec.CPUs, 2.0)
	assert.Eq(t, spec.Memory, int64(4<<30))
	assert.NoDiff(t, []string{
		"claude", "-p", "do the thing",
		"--model", "best-model",
		"--max-turns", "50",
		"--output-format", "stream-json",
		"--verbose",
	}, spec.Command)
	assert.NoDiff(t, map[string]string{
		"WORKSPACE_ID":   "0efff993-f2b2-4fd2-8788-0fa819e034b3",
		"WORKSPACE_NAME": "ws-name",
		"AGENT_PROVIDER": "anthropic",
		"AGENT_MODEL":    "best-model",
		"CLAUDE_MODEL":   "best-model",
		"MAX_TURNS":      "50",
		"TASK_PROMPT":    "do the thing",
		"GIT_USER_NAME":  "dev",
		"GIT_USER_EMAIL": "dev@example.com",
	}, spec.Env)
	paths := make([]string, len(spec.Files))
	for i, f := range spec.Files {
		paths[i] = f.Path
	}
	assert.NoDiff(t, []string{"/home/agent/.claude/CLAUDE.md", "/home/agent/.codex/AGENTS.md", settingsPath}, paths)
}

func TestRun_SandboxSpec_usesHostEnvAndPromptFile(t *testing.T) {
	t.Parallel()

	host := map[string]string{"CODEX_API_KEY": "sk-codex-test", "HOST_TOKEN": "secret"}
	r := newRun(noProxy, func(cfg *task.Config) {
		cfg.Agent = &task.Agent{
			Provider: provider.Provider{Name: provider.ModelProviderOpenAI},
			EnvVars:  map[string]string{"TOKEN": "${HOST_TOKEN}"},
		}
		cfg.Source = task.Source{PromptFile: "TASK.md"}
	})
	r.BasePath = t.TempDir()
	testutil.WriteFile(t, r.Dir().TaskFile("TASK.md"), "do it")

	spec, err := r.SandboxSpec(func(key string) string { return host[key] })

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, spec.Command[0], "codex")
	assert.Eq(t, spec.Command[2], "Follow the instructions in /task/TASK.md")
	assert.Eq(t, spec.Env["CODEX_API_KEY"], "sk-codex-test")
	assert.Eq(t, spec.Env["TOKEN"], "secret")
	files := make(map[string]string)
	for _, f := range spec.Files {
		files[f.Path] = string(f.Content)
	}
	assert.Eq(t, files["/task/TASK.md"], "do it")
	assert.Contains(t, files["/home/agent/.codex/AGENTS.md"], "Commit")
	assert.Eq(t, len(files), 3)
}

func TestRun_SandboxSpec_specFile_isNamedInThePrompt(t *testing.T) {
	t.Parallel()

	r := newRun(noProxy, func(cfg *task.Config) {
		cfg.Source = task.Source{SpecFile: "SPEC.md"}
	})
	r.BasePath = t.TempDir()
	testutil.WriteFile(t, r.Dir().TaskFile("SPEC.md"), "the spec")

	spec, err := r.SandboxSpec(noEnv)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Contains(t, spec.Command[2], "The specification of the task is in /task/SPEC.md")
	assert.Eq(t, spec.Env["TASK_PROMPT"], spec.Command[2])
	files := make(map[string]string)
	for _, f := range spec.Files {
		files[f.Path] = string(f.Content)
	}
	assert.Eq(t, files["/task/SPEC.md"], "the spec")
}

func TestRun_SandboxSpec_invalidResources_fails(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		resources task.Resources
	}{
		{"cpu", task.Resources{CPU: "many", Memory: "4G"}},
		{"memory", task.Resources{CPU: "2", Memory: "lots"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRun(noProxy, func(cfg *task.Config) { cfg.Resources = &tt.resources })

			_, err := r.SandboxSpec(noEnv)

			assert.ErrVal(t, err).Contains(tt.name).Fatal()
		})
	}
}

func TestRun_SandboxSpec_network(t *testing.T) {
	t.Parallel()

	anthropic := []string{".anthropic.com"}
	tests := []struct {
		name string
		opt  task.Opt
		want sandbox.Network
	}{
		{
			name: "no_proxy",
			opt: func(cfg *task.Config) {
				cfg.NoProxy = true
				cfg.Network = task.Network{Name: "shared", Subnet: "10.1.0.0/24", Gateway: "10.1.0.1"}
			},
			want: sandbox.Network{Open: true, Name: "shared", Subnet: "10.1.0.0/24", Gateway: "10.1.0.1"},
		},
		{
			name: "proxy_defaults",
			opt: func(cfg *task.Config) {
				cfg.Network.Proxy.AllowList = []string{"example.com"}
			},
			want: sandbox.Network{
				Allow:      append([]string{"example.com"}, anthropic...),
				ProxyImage: task.DefaultProxyImage,
				ProxyPort:  task.DefaultProxyPort,
			},
		},
		{
			name: "proxy_configured",
			opt: func(cfg *task.Config) {
				cfg.Network.Proxy = task.Proxy{Image: "squid:v2", Port: 8080, AllowList: []string{"example.com"}}
				cfg.Network.AllowListExtra = []string{"extra.org"}
			},
			want: sandbox.Network{
				Allow:      append([]string{"example.com"}, append(anthropic, "extra.org")...),
				ProxyImage: "squid:v2",
				ProxyPort:  8080,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRun(tt.opt)

			spec, err := r.SandboxSpec(noEnv)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.NoDiff(t, tt.want, spec.Network)
		})
	}
}
