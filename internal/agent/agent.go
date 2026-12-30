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
	"path"
	"strconv"
	"strings"

	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/template"
)

// Values used to start agents: the default prompt, the Claude settings file,
// the guidelines files for Claude and Codex and the folder of the task files in
// the sandbox, and the names of the Codex and OpenAI keys.
const (
	defaultPrompt    = "Read the source code in the current directory and complete the task"
	settingsFile     = "/home/agent/.claude/settings.json"
	claudeGuidelines = "/home/agent/.claude/CLAUDE.md"
	codexGuidelines  = "/home/agent/.codex/AGENTS.md"
	taskDir          = "/task"
	codexKey         = "CODEX_API_KEY"
	openAIKey        = "OPENAI_API_KEY"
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

// Input is what an agent gets from dwoe besides its settings: the guidelines,
// the names of the prompt file and the spec file, and the task files, whose
// paths are base names.
type Input struct {
	Guidelines []byte
	PromptFile string
	SpecFile   string
	Files      []File
}

// NewLaunch returns the command, environment and files that start the agent
// described by cfg, with the guidelines and the task files of in. The prompt is
// the task prompt, an instruction to follow the prompt file, or a default one,
// and it says where the spec file is if there is one. The credentials of the
// provider and the values of env_vars are read from the host with lookup.
func NewLaunch(cfg *task.Agent, in Input, lookup func(string) string) (Launch, error) {
	p := cfg.Provider
	prompt := taskPrompt(cfg, in)

	launch := Launch{
		Files: inputFiles(in),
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
		launch.Files = append(launch.Files, File{Path: settingsFile, Content: settings})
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

// taskPrompt returns the prompt configured in cfg or one that points to the
// prompt file of in, and an empty string if neither is set. With a spec file
// the prompt also says where that is, after the default prompt if there is no
// other.
func taskPrompt(cfg *task.Agent, in Input) string {
	prompt := cfg.TaskPrompt
	if prompt == "" && in.PromptFile != "" {
		prompt = fmt.Sprintf("Follow the instructions in %s", path.Join(taskDir, in.PromptFile))
	}
	if in.SpecFile == "" {
		return prompt
	}
	if prompt == "" {
		prompt = defaultPrompt
	}
	return fmt.Sprintf("%s\n\nThe specification of the task is in %s", prompt, path.Join(taskDir, in.SpecFile))
}

// inputFiles returns the guidelines for Claude and Codex and the task files
// under the task folder.
func inputFiles(in Input) []File {
	var files []File
	if len(in.Guidelines) > 0 {
		files = append(files,
			File{Path: claudeGuidelines, Content: in.Guidelines},
			File{Path: codexGuidelines, Content: in.Guidelines},
		)
	}
	for _, f := range in.Files {
		files = append(files, File{Path: path.Join(taskDir, f.Path), Content: f.Content})
	}
	return files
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
