package sentinel

import (
	"testing"

	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

func TestSentinel_FromConfig(t *testing.T) {
	t.Parallel()
	cfg := task.Config{
		Name:           "test-task",
		Description:    "a test task",
		Source:         task.Source{LocalPath: "/source"},
		ContinuePolicy: task.ContinuePolicyResume,
	}

	sen := FromConfig(&cfg)

	assert.NotEq(t, sen.hash, "")
}

func TestSentinel_FromFile(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	filePath := baseDir + "/" + sentinelFile
	testHash := "hash-value"
	testutil.WriteFile(t, filePath, testHash)

	sen := FromDir(baseDir)

	assert.Eq(t, sen.hash, testHash)
}

func TestSentinel_SameHash(t *testing.T) {
	t.Parallel()

	// the configs are considered to be the same if the only changes
	// are name and/or continuation policy, as it means that there
	// are no changes to agentic configuration or task prompt
	configs := []task.Config{
		{Name: "task-1", ContinuePolicy: task.ContinuePolicyDefault},
		{Name: "task-2", ContinuePolicy: task.ContinuePolicyResume},
		{Name: "task-3", ContinuePolicy: task.ContinuePolicyResume},
	}

	var hash string
	for _, cfg := range configs {
		hashed := FromConfig(&cfg).hash
		if hash == "" {
			hash = hashed
		} else {
			assert.Eq(t, hash, hashed)
		}
	}
}

func TestSentinel_DifferentHash(t *testing.T) {
	t.Parallel()

	configs := []task.Config{
		{
			Name:           "task-1",
			ContinuePolicy: task.ContinuePolicyDefault,
		},
		{
			Name:           "task-1",
			ContinuePolicy: task.ContinuePolicyResume,
			Agent:          &task.Agent{Provider: provider.Provider{Model: "model-1"}},
		},
		{
			Name:           "task-1",
			ContinuePolicy: task.ContinuePolicyResume,
			Agent:          &task.Agent{Provider: provider.Provider{Model: "model-2"}},
			Source:         task.Source{PromptFile: "prompt.md"},
			Description:    "a different task",
		},
	}

	var hash string
	for _, cfg := range configs {
		hashed := FromConfig(&cfg).hash
		if hash == "" {
			hash = hashed
		} else {
			assert.NotEq(t, hash, hashed)
		}
	}
}

func TestSentinel_Equal(t *testing.T) {
	t.Parallel()
	cfg1 := task.Config{
		Name:           "task-1",
		Description:    "a test task",
		Source:         task.Source{LocalPath: "/source"},
		ContinuePolicy: task.ContinuePolicyResume,
	}
	cfg2 := task.Config{
		Name:           "task-2",
		Description:    "a different test task",
		Source:         task.Source{LocalPath: "/source"},
		ContinuePolicy: task.ContinuePolicyDefault,
	}

	sen1 := FromConfig(&cfg1)
	sen2 := FromConfig(&cfg2)

	assert.True(t, Equal(sen1, sen1))
	assert.True(t, Equal(sen2, sen2))
	assert.True(t, !Equal(sen1, sen2))
}

func TestSentinel_Match(t *testing.T) {
	t.Parallel()
	cfg := task.Config{
		Name:           "task-1",
		Description:    "a test task",
		Source:         task.Source{LocalPath: "/source"},
		ContinuePolicy: task.ContinuePolicyResume,
	}
	sen := FromConfig(&cfg)

	assert.True(t, sen.Match(&cfg))

	cfg.Agent = &task.Agent{Provider: provider.Provider{Model: "different-model"}}
	assert.True(t, !sen.Match(&cfg))
}

func TestSentinel_Write(t *testing.T) {
	t.Parallel()
	baseDir := t.TempDir()
	cfg := task.Config{
		Name:           "task-1",
		Description:    "a test task",
		Source:         task.Source{LocalPath: "/source"},
		ContinuePolicy: task.ContinuePolicyResume,
	}
	sen := FromConfig(&cfg)

	err := sen.Write(baseDir)

	assert.ErrVal(t, err).Nil().Fatal()
	written := testutil.ReadFile(t, sentinelPath(baseDir))
	assert.Eq(t, sen.hash, written)
}
