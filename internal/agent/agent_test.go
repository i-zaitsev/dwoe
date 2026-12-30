// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package agent

import (
	"os"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/pkg/assert"
)

const settingsPath = "/home/agent/.claude/settings.json"

func TestMain(m *testing.M) {
	provider.RegisterDefaultProviders()
	os.Exit(m.Run())
}

func noEnv(string) string { return "" }

func fromMap(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func agentConfig(agent task.Agent) *task.Agent {
	cfg := task.New("job",
		func(c *task.Config) {
			c.NoProxy = true
			c.Agent = &agent
		},
		task.WithGlobals(task.NewGlobal()),
		task.WithDefaults(),
	)
	return cfg.Agent
}

func TestNewLaunch_anthropic(t *testing.T) {
	t.Parallel()

	cfg := agentConfig(task.Agent{
		Provider:    provider.Provider{Name: provider.ModelProviderAnthropic, Model: "best-model"},
		MaxTurns:    50,
		TaskPrompt:  "do the thing",
		Permissions: []string{"Read(*)"},
	})

	launch, err := NewLaunch(cfg, Input{}, noEnv)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, []string{
		"claude", "-p", "do the thing",
		"--model", "best-model",
		"--max-turns", "50",
		"--output-format", "stream-json",
		"--verbose",
	}, launch.Command)
	assert.NoDiff(t, map[string]string{
		"AGENT_PROVIDER": "anthropic",
		"AGENT_MODEL":    "best-model",
		"CLAUDE_MODEL":   "best-model",
		"MAX_TURNS":      "50",
		"TASK_PROMPT":    "do the thing",
	}, launch.Env)
	assert.Len(t, launch.Files, 1)
	assert.Eq(t, launch.Files[0].Path, settingsPath)
	assert.Contains(t, string(launch.Files[0].Content), `"Read(*)"`)
}

func TestNewLaunch_openai(t *testing.T) {
	t.Parallel()

	cfg := agentConfig(task.Agent{
		Provider:   provider.Provider{Name: provider.ModelProviderOpenAI, Model: "test-model"},
		TaskPrompt: "do the thing",
	})

	launch, err := NewLaunch(cfg, Input{}, noEnv)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, []string{
		"codex", "exec", "do the thing",
		"--model", "test-model",
		"--skip-git-repo-check",
		"--dangerously-bypass-approvals-and-sandbox",
		"--json",
	}, launch.Command)
	assert.Eq(t, launch.Env["AGENT_PROVIDER"], "openai")
	assert.Eq(t, launch.Env["AGENT_MODEL"], "test-model")
	assert.Len(t, launch.Files, 0)
}

func TestNewLaunch_noop(t *testing.T) {
	t.Parallel()

	cfg := agentConfig(task.Agent{
		Provider:   provider.Provider{Name: provider.ModelProviderNoop},
		TaskPrompt: "do the thing",
		EnvVars:    map[string]string{"NOOP_SLEEP": "5"},
	})

	launch, err := NewLaunch(cfg, Input{}, fromMap(map[string]string{"ANTHROPIC_API_KEY": "secret"}))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, launch.Command, 5)
	assert.NoDiff(t, []string{"sh", "-c"}, launch.Command[:2])
	assert.NoDiff(t, []string{"noop", "do the thing"}, launch.Command[3:])
	assert.Len(t, launch.Files, 0)
	assert.Eq(t, launch.Env["AGENT_PROVIDER"], "noop")
	assert.Eq(t, launch.Env["NOOP_SLEEP"], "5")
	assert.Eq(t, launch.Env["ANTHROPIC_API_KEY"], "")
}

func TestNewLaunch_defaultProvider_isAnthropic(t *testing.T) {
	t.Parallel()

	cfg := agentConfig(task.Agent{Provider: provider.Provider{Model: "test-model"}})

	launch, err := NewLaunch(cfg, Input{}, noEnv)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, launch.Command[0], "claude")
	assert.Eq(t, launch.Env["AGENT_PROVIDER"], "anthropic")
}

func TestNewLaunch_unknownProvider_fails(t *testing.T) {
	t.Parallel()

	_, err := NewLaunch(&task.Agent{}, Input{}, noEnv)

	assert.ErrVal(t, err).Contains("provider").Fatal()
}

func TestNewLaunch_prompt(t *testing.T) {
	t.Parallel()

	const (
		promptFile = "TASK.md"
		specFile   = "SPEC.md"
		followFile = "Follow the instructions in /task/TASK.md"
		readSpec   = "\n\nThe specification of the task is in /task/SPEC.md"
	)
	tests := []struct {
		name       string
		taskPrompt string
		promptFile string
		specFile   string
		wantArg    string
		wantEnv    string
	}{
		{"prompt_file", "", promptFile, "", followFile, followFile},
		{"prompt_file_and_task_prompt", "do the thing", promptFile, "", "do the thing", "do the thing"},
		{"task_prompt", "do the thing", "", "", "do the thing", "do the thing"},
		{"no_prompt", "", "", "", defaultPrompt, ""},
		{"spec_file", "", "", specFile, defaultPrompt + readSpec, defaultPrompt + readSpec},
		{"prompt_file_and_spec_file", "", promptFile, specFile, followFile + readSpec, followFile + readSpec},
		{"task_prompt_and_spec_file", "do the thing", "", specFile, "do the thing" + readSpec, "do the thing" + readSpec},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := agentConfig(task.Agent{TaskPrompt: tt.taskPrompt})

			launch, err := NewLaunch(cfg, Input{PromptFile: tt.promptFile, SpecFile: tt.specFile}, noEnv)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, launch.Command[2], tt.wantArg)
			if tt.wantEnv == "" {
				assert.NoKey(t, launch.Env, "TASK_PROMPT")
				return
			}
			assert.Eq(t, launch.Env["TASK_PROMPT"], tt.wantEnv)
		})
	}
}

func TestNewLaunch_auth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		provider provider.ModelProviderName
		host     map[string]string
		want     map[string]string
		absent   []string
	}{
		{
			name:     "anthropic_passes_what_is_set",
			provider: provider.ModelProviderAnthropic,
			host:     map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "tok", "OPENAI_API_KEY": "sk-other"},
			want:     map[string]string{"CLAUDE_CODE_OAUTH_TOKEN": "tok"},
			absent:   []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY"},
		},
		{
			name:     "openai_passes_both_keys",
			provider: provider.ModelProviderOpenAI,
			host:     map[string]string{"CODEX_API_KEY": "sk-codex", "OPENAI_API_KEY": "sk-openai"},
			want:     map[string]string{"CODEX_API_KEY": "sk-codex", "OPENAI_API_KEY": "sk-openai"},
		},
		{
			name:     "openai_key_fills_codex_key",
			provider: provider.ModelProviderOpenAI,
			host:     map[string]string{"OPENAI_API_KEY": "sk-openai"},
			want:     map[string]string{"CODEX_API_KEY": "sk-openai", "OPENAI_API_KEY": "sk-openai"},
		},
		{
			name:     "openai_without_keys",
			provider: provider.ModelProviderOpenAI,
			absent:   []string{"CODEX_API_KEY", "OPENAI_API_KEY"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := agentConfig(task.Agent{Provider: provider.Provider{Name: tt.provider}})

			launch, err := NewLaunch(cfg, Input{}, fromMap(tt.host))

			assert.ErrVal(t, err).Nil().Fatal()
			for key, want := range tt.want {
				assert.Eq(t, launch.Env[key], want)
			}
			for _, key := range tt.absent {
				assert.NoKey(t, launch.Env, key)
			}
		})
	}
}

func TestNewLaunch_envVars_expandFromHost(t *testing.T) {
	t.Parallel()

	cfg := agentConfig(task.Agent{
		EnvVars: map[string]string{
			"TOKEN":   "${HOST_TOKEN}",
			"MISSING": "$NOT_SET",
			"PLAIN":   "value",
		},
	})

	launch, err := NewLaunch(cfg, Input{}, fromMap(map[string]string{"HOST_TOKEN": "secret"}))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, launch.Env["TOKEN"], "secret")
	assert.Eq(t, launch.Env["PLAIN"], "value")
	assert.HasKey(t, launch.Env, "MISSING")
	assert.Eq(t, launch.Env["MISSING"], "")
}

func TestNewLaunch_taskFiles_areOutsideTheWorkspace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		provider provider.ModelProviderName
	}{
		{"anthropic", provider.ModelProviderAnthropic},
		{"openai", provider.ModelProviderOpenAI},
		{"noop", provider.ModelProviderNoop},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := agentConfig(task.Agent{Provider: provider.Provider{Name: tt.provider, Model: "m"}})
			in := Input{
				Guidelines: []byte("rules"),
				PromptFile: "prompt.md",
				Files: []File{
					{Path: "prompt.md", Content: []byte("do it")},
					{Path: "spec.md", Content: []byte("the spec")},
				},
			}

			launch, err := NewLaunch(cfg, in, noEnv)

			assert.ErrVal(t, err).Nil().Fatal()
			files := make(map[string]string)
			for _, f := range launch.Files {
				files[f.Path] = string(f.Content)
			}
			assert.Eq(t, files["/home/agent/.claude/CLAUDE.md"], "rules")
			assert.Eq(t, files["/home/agent/.codex/AGENTS.md"], "rules")
			assert.Eq(t, files["/task/prompt.md"], "do it")
			assert.Eq(t, files["/task/spec.md"], "the spec")
			assert.Contains(t, launch.Env["TASK_PROMPT"], "Follow the instructions in /task/prompt.md")
		})
	}
}
