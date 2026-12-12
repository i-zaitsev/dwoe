// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package agent turns the agent settings of a task into the command,
// environment and files that start the agent CLI.
package agent

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/template"
)

// Values used to start agents: the default prompt, the Claude settings file in
// the sandbox, and the names of the Codex and OpenAI keys.
const (
	defaultPrompt = "Read the source code and task files in the current directory and complete the task"
	settingsFile  = "/home/agent/.claude/settings.json"
	codexKey      = "CODEX_API_KEY"
	openAIKey     = "OPENAI_API_KEY"
)

// File is a file that an agent needs inside the sandbox.
type File struct {
	Path    string
	Content []byte
}

// Launch is what starts an agent in a sandbox: the command, the environment
// variables and the files to place.
type Launch struct {
	Command []string
	Env     map[string]string
	Files   []File
}

// NewLaunch returns the command, environment and files that start the agent
// described by cfg. The prompt is the task prompt, an instruction to follow
// promptFile, or a default one. The credentials of the provider and the values
// of env_vars are read from the host with lookup.
func NewLaunch(cfg *task.Agent, promptFile string, lookup func(string) string) (Launch, error) {
	p := cfg.Provider
	prompt := taskPrompt(cfg, promptFile)

	launch := Launch{
		Env: map[string]string{
			"AGENT_PROVIDER": p.Name.String(),
			"AGENT_MODEL":    p.Model,
			"CLAUDE_MODEL":   p.Model,
			"MAX_TURNS":      strconv.Itoa(cfg.MaxTurns),
		},
	}
	if prompt == "" {
		prompt = defaultPrompt
	} else {
		launch.Env["TASK_PROMPT"] = prompt
	}
	for _, key := range p.AuthEnvVars {
		if val := lookup(key); val != "" {
			launch.Env[key] = val
		}
	}
	for key, val := range cfg.EnvVars {
		expanded := os.Expand(val, lookup)
		if expanded == "" && strings.Contains(val, "$") {
			slog.Warn("env var resolved to empty", "key", key, "template", val)
		}
		launch.Env[key] = expanded
	}

	switch p.Name {
	case provider.ModelProviderAnthropic:
		settings, err := template.SettingsJSON(&template.Data{Permissions: cfg.Permissions})
		if err != nil {
			return Launch{}, err
		}
		launch.Files = []File{{Path: settingsFile, Content: settings}}
		launch.Command = []string{
			"claude", "-p", prompt,
			"--model", p.Model,
			"--max-turns", strconv.Itoa(cfg.MaxTurns),
			"--output-format", "stream-json",
			"--verbose",
		}
	case provider.ModelProviderOpenAI:
		useOpenAIKeyForCodex(launch.Env)
		launch.Command = []string{
			"codex", "exec", prompt,
			"--model", p.Model,
			"--skip-git-repo-check",
			"--dangerously-bypass-approvals-and-sandbox",
			"--json",
		}
	case provider.ModelProviderNoop:
		launch.Command = []string{"sh", "-c", noopScript, "noop", prompt}
	default:
		return Launch{}, fmt.Errorf("agent: unknown provider %q", p.Name)
	}
	return launch, nil
}

// taskPrompt returns the prompt configured in cfg or one that points to
// promptFile, and an empty string if neither is set.
func taskPrompt(cfg *task.Agent, promptFile string) string {
	if cfg.TaskPrompt != "" {
		return cfg.TaskPrompt
	}
	if promptFile != "" {
		return fmt.Sprintf("Follow the instructions in %s", promptFile)
	}
	return ""
}

// useOpenAIKeyForCodex makes either key work: codex exec authenticates with
// CODEX_API_KEY only, while OPENAI_API_KEY is the more familiar one.
func useOpenAIKeyForCodex(env map[string]string) {
	if env[codexKey] != "" {
		return
	}
	if env[openAIKey] == "" {
		slog.Warn("agent: no CODEX_API_KEY or OPENAI_API_KEY in the environment")
		return
	}
	env[codexKey] = env[openAIKey]
}
