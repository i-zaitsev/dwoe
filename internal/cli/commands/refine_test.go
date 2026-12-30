package commands

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
	"github.com/i-zaitsev/pkg/cmd"
)

func TestRefineCmd_Parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		args       []string
		wantParent string
		wantDo     string
		wantWork   string
		wantName   string
		wantDetach bool
	}{
		{
			name:       "do_long",
			args:       []string{"--do", "extend it", "parent-ws"},
			wantParent: "parent-ws",
			wantDo:     "extend it",
		},
		{
			name:       "do_short",
			args:       []string{"-d", "extend it", "parent-ws"},
			wantParent: "parent-ws",
			wantDo:     "extend it",
		},
		{
			name:       "work_long",
			args:       []string{"--work", "task.md", "parent-ws"},
			wantParent: "parent-ws",
			wantWork:   "task.md",
		},
		{
			name:       "work_short",
			args:       []string{"-w", "task.md", "parent-ws"},
			wantParent: "parent-ws",
			wantWork:   "task.md",
		},
		{
			name:       "detach_long",
			args:       []string{"--detach", "--do", "x", "parent-ws"},
			wantParent: "parent-ws",
			wantDo:     "x",
			wantDetach: true,
		},
		{
			name:       "detach_short",
			args:       []string{"-D", "--do", "x", "parent-ws"},
			wantParent: "parent-ws",
			wantDo:     "x",
			wantDetach: true,
		},
		{
			name:       "with_name",
			args:       []string{"--name", "child", "--do", "x", "parent-ws"},
			wantParent: "parent-ws",
			wantDo:     "x",
			wantName:   "child",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmd := new(cmdRefine)
			assert.ErrVal(t, cmd.Parse(tc.args)).Nil().Fatal()
			assert.Eq(t, cmd.parentNameOrID, tc.wantParent)
			assert.Eq(t, cmd.do, tc.wantDo)
			assert.Eq(t, cmd.work, tc.wantWork)
			assert.Eq(t, cmd.name, tc.wantName)
			assert.Eq(t, cmd.detach, tc.wantDetach)
		})
	}
}

func TestRefineCmd_Parse_MissingParent(t *testing.T) {
	t.Parallel()
	c := new(cmdRefine)
	err := c.Parse([]string{"--do", "x"})
	assert.ErrVal(t, err).As(new(*cmd.ErrArgMissing)).Fatal()
}

func TestRefineCmd_Parse_MissingDoAndWork(t *testing.T) {
	t.Parallel()
	cmd := new(cmdRefine)
	err := cmd.Parse([]string{"parent-ws"})
	assert.ErrVal(t, err).NotNil().Fatal()
	assert.Contains(t, err.Error(), "either --do or --work is required")
}

func TestRefineCmd_Parse_DoAndWorkConflict(t *testing.T) {
	t.Parallel()
	c := new(cmdRefine)
	err := c.Parse([]string{"--do", "x", "--work", "f.md", "parent-ws"})
	assert.ErrVal(t, err).As(new(*cmd.ErrArgMutuallyExclusive)).Fatal()
	assert.Eq(t, err.Error(), "refine: mutually exclusive arguments: --do, --work")
}

func TestRefineCmd_Parse_UnknownFlag(t *testing.T) {
	t.Parallel()
	c := new(cmdRefine)
	err := c.Parse([]string{"--bogus", "parent-ws"})
	assert.ErrVal(t, err).Contains("flag provided but not defined").Fatal()
}

func createCompletedParent(t *testing.T, setup *cmdTestSetup, id string) {
	t.Helper()
	rec := setup.seed(t, id, "completed", refineNow())
	setup.commitWork(t, rec, 0)
}

func refineNow() *time.Time {
	t := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)
	return &t
}

func TestRefineCmd_Run_RejectsActive(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"running", "pending"} {
		t.Run(status, func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			if status == "running" {
				setup.seedRunning(t, "ws-1", refineNow())
			} else {
				setup.seed(t, "ws-1", status, refineNow())
			}
			cmd := &cmdRefine{parentNameOrID: "ws-1", do: "extend it"}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).NotNil().Fatal()
			assert.Contains(t, err.Error(), "still "+status)
		})
	}
}

func TestRefineCmd_Run_Detach(t *testing.T) {
	t.Parallel()

	t.Run("do", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		createCompletedParent(t, setup, "ws-done")
		cmd := &cmdRefine{parentNameOrID: "ws-done", do: "extend it", detach: true}

		err := cmd.Run(setup.env)

		assert.ErrVal(t, err).Nil().Fatal()
		assert.ContainsAll(t, setup.stdout.String(),
			"Refining workspace:",
			"Parent:",
			"Status: running",
			"View logs:",
		)
	})

	t.Run("work", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		createCompletedParent(t, setup, "ws-done")
		workFile := filepath.Join(t.TempDir(), "prompt.md")
		testutil.WriteFile(t, workFile, "do the thing from file")
		cmd := &cmdRefine{parentNameOrID: "ws-done", work: workFile, detach: true}

		err := cmd.Run(setup.env)

		assert.ErrVal(t, err).Nil().Fatal()
		assert.ContainsAll(t, setup.stdout.String(), "Refining workspace:")
		runs, err := setup.env.Viewer().List()
		assert.ErrVal(t, err).Nil().Fatal()
		var prompts []string
		for _, r := range runs {
			if r.ParentID == "ws-done" {
				prompts = append(prompts, r.Task.Agent.TaskPrompt)
			}
		}
		assert.NoDiff(t, []string{"do the thing from file"}, prompts)
	})

	t.Run("creates_new_state_entry", func(t *testing.T) {
		t.Parallel()
		setup := newCmdTestSetup(t)
		createCompletedParent(t, setup, "ws-done")
		before := setup.count(t)
		cmd := &cmdRefine{parentNameOrID: "ws-done", do: "extend it", detach: true}

		err := cmd.Run(setup.env)

		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, setup.count(t), before+1)
		assert.Eq(t, setup.stored(t, "ws-done").Status, "completed")
	})
}

func TestRefineCmd_Run_Attached(t *testing.T) {
	t.Parallel()
	setup := newCmdTestSetup(t)
	setup.script = exitWith(0, "log-line-1\n<promise>DONE</promise>\n")
	createCompletedParent(t, setup, "ws-done")
	cmd := &cmdRefine{parentNameOrID: "ws-done", do: "extend it"}

	err := cmd.Run(setup.env)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.ContainsAll(t, setup.stdout.String(), "log-line-1", "completed")
}

func TestRefineCmd_Run_continuesFrom(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		commits int
		want    string
	}{
		{"no_commits", 0, "(no commits since its start)"},
		{"one_commit", 1, "(1 commit since its start)"},
		{"three_commits", 3, "(3 commits since its start)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			setup := newCmdTestSetup(t)
			rec := setup.seed(t, "ws-done", "completed", refineNow())
			setup.commitWork(t, rec, tt.commits)
			testutil.WriteFile(t, filepath.Join(rec.Dir().Work(), "left.txt"), "not committed")
			head := mustGit(t, rec.Dir().Work(), "rev-parse", "--short=7", "HEAD")
			cmd := &cmdRefine{parentNameOrID: "ws-done", do: "extend it", detach: true}

			err := cmd.Run(setup.env)

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Contains(t, setup.stdout.String(), "- Continues from: "+head+" of ws-done-name "+tt.want+"\n")
		})
	}
}
