// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package web

import (
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestResolvePromptContent(t *testing.T) {
	base := t.TempDir()
	testutil.WriteFile(t, filepath.Join(base, "task", "prompt.md"), "file content")
	testutil.WriteFile(t, filepath.Join(base, "workspace", "prompt.md"), "written by the agent")
	testutil.WriteFile(t, filepath.Join(base, "outside.md"), "outside the task folder")

	tests := []struct {
		name       string
		taskPrompt string
		promptFile string
		want       string
	}{
		{"inline_prompt_wins", "inline body", "prompt.md", "inline body"},
		{"reads_the_task_folder", "", "prompt.md", "file content"},
		{"missing_file", "", "missing.md", ""},
		{"empty_when_none", "", "", ""},
		{"absolute_path_is_not_followed", "", "/etc/passwd", ""},
		{"traversal_is_not_followed", "", "../outside.md", ""},
		{"nested_traversal_is_not_followed", "", "sub/../../outside.md", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := &run.Run{
				Record: &run.Record{ID: "test-id", Name: "test-ws"},
				Task: &task.Config{
					Agent:  &task.Agent{TaskPrompt: tt.taskPrompt},
					Source: task.Source{PromptFile: tt.promptFile},
				},
			}
			ws.BasePath = base
			assert.Eq(t, resolvePromptContent(ws), tt.want)
		})
	}
}
