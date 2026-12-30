// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
	"github.com/i-zaitsev/pkg/cmd"
)

func init() {
	none := make(map[string]Command)
	RegisterCommands(none)
}

func testEnv() (*Env, *bytes.Buffer, *bytes.Buffer) {
	var stdout, stderr bytes.Buffer
	return NewEnv(&stdout, &stderr), &stdout, &stderr
}

func TestParseGlobalFlags_FromArgs(t *testing.T) {
	dataDir := defaultDataDir()

	testCases := []struct {
		args []string
		want GlobalFlags
	}{
		{
			args: nil,
			want: GlobalFlags{runtime: "docker", dataDir: dataDir},
		},
		{
			args: []string{"list"},
			want: GlobalFlags{runtime: "docker", dataDir: dataDir},
		},
		{
			args: []string{"--datadir", "/tmp", "run", "task.yaml"},
			want: GlobalFlags{runtime: "docker", dataDir: "/tmp"},
		},
		{
			args: []string{"--noproxy", "run", "task.yaml"},
			want: GlobalFlags{runtime: "docker", dataDir: dataDir, noProxy: true},
		},
		{
			args: []string{"--sourcedir", "/src", "batch", "tasks"},
			want: GlobalFlags{runtime: "docker", dataDir: dataDir, sourceDir: "/src"},
		},
		{
			args: []string{"--model", "claude-sonnet-4-6", "run", "task.yaml"},
			want: GlobalFlags{runtime: "docker", dataDir: dataDir, model: "claude-sonnet-4-6"},
		},
		{
			args: []string{"--taskname", "my-task", "fire", "--repo", "https://example.com/repo"},
			want: GlobalFlags{runtime: "docker", dataDir: dataDir, taskName: "my-task"},
		},
	}
	for _, tc := range testCases {
		t.Run(fmt.Sprintf("args=%v", tc.args), func(t *testing.T) {
			got, _, err := parseGlobalFlags(tc.args, noEnv)
			assert.ErrVal(t, err).Nil().Fatal()
			if diff := cmp.Diff(tc.want, *got, cmp.AllowUnexported(GlobalFlags{})); diff != "" {
				t.Fatalf("flags mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseGlobalFlags_RestArgs(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		args, rest []string
	}{
		{nil, nil},
		{[]string{"--datadir", "/tmp"}, []string{}},
		{[]string{"--noproxy", "run", "task.yaml"}, []string{"run", "task.yaml"}},
	}
	for _, tc := range testCases {
		t.Run(fmt.Sprintf("args=%v", tc.args), func(t *testing.T) {
			_, rest, err := parseGlobalFlags(tc.args, noEnv)
			assert.ErrVal(t, err).Nil().Fatal()
			if diff := cmp.Diff(tc.rest, rest); diff != "" {
				t.Fatalf("rest mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestRunNoArgs(t *testing.T) {
	e, stdout, _ := testEnv()

	err := Run(e, nil)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Contains(t, stdout.String(), "Usage:")
}

func TestRun_relativeDataDir_isMadeAbsolute(t *testing.T) {
	t.Chdir(t.TempDir())
	e, _, _ := testEnv()

	err := Run(e, []string{"--datadir", "data"})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.True(t, filepath.IsAbs(e.DataDir()))
	assert.Eq(t, filepath.Base(e.DataDir()), "data")
}

func TestRunUnknownCommand(t *testing.T) {
	e, _, _ := testEnv()

	err := Run(e, []string{"bogus"})

	assert.ErrVal(t, err).NotNil().Fatal()
	assert.ErrVal(t, err).Is(ErrUnknownCommand).Fatal()
}

func TestRunHelp(t *testing.T) {
	for _, arg := range []string{"help", "--help", "-h"} {
		t.Run(arg, func(t *testing.T) {
			e, stdout, _ := testEnv()
			err := Run(e, []string{arg})
			assert.ErrVal(t, err).Nil().Fatal()

			out := stdout.String()
			assert.ContainsAll(t, out, "Usage:", "Flags:", "Commands:")
		})
	}
}

func TestBuildUsage(t *testing.T) {
	prev := registry
	defer func() { registry = prev }()

	registry = map[string]Command{
		"alpha": &stubCmd{name: "alpha", desc: "First command", args: "<file>"},
		"beta":  &stubCmd{name: "beta", desc: "Second command", args: ""},
	}

	out := buildUsage()

	for _, want := range []string{"Commands:", "alpha", "beta", "First command", "Second command", "<file>"} {
		assert.Contains(t, out, want)
	}

	alphaIdx := strings.Index(out, "alpha")
	betaIdx := strings.Index(out, "beta")
	if alphaIdx > betaIdx {
		t.Error("commands not sorted alphabetically")
	}
}

func TestDispatchCmdHelp(t *testing.T) {
	prev := registry
	defer func() { registry = prev }()

	registry = map[string]Command{
		"test": &helpableStubCmd{name: "test", desc: "A test command", args: "<arg>"},
	}

	e, stdout, _ := testEnv()
	err := dispatchCmd(e, "test", []string{"-h"})
	assert.ErrVal(t, err).Nil().Fatal()
	out := stdout.String()
	assert.Contains(t, out, "A test command")
	assert.Contains(t, out, "Usage:")
}

type stubCmd struct {
	name string
	desc string
	args string
}

func (s *stubCmd) Name() string         { return s.name }
func (s *stubCmd) Desc() string         { return s.desc }
func (s *stubCmd) Args() string         { return s.args }
func (s *stubCmd) Parse([]string) error { return nil }
func (s *stubCmd) Run(*Env) error       { return nil }

type helpableStubCmd struct {
	name string
	desc string
	args string
}

func (s *helpableStubCmd) Name() string   { return s.name }
func (s *helpableStubCmd) Desc() string   { return s.desc }
func (s *helpableStubCmd) Args() string   { return s.args }
func (s *helpableStubCmd) Run(*Env) error { return nil }

func (s *helpableStubCmd) Parse(args []string) error {
	return cmd.NewFlagSet(s).Parse(args)
}

type probeCmd struct {
	runner func(e *Env) error
}

func (c *probeCmd) Name() string         { return "probe" }
func (c *probeCmd) Desc() string         { return "Probe the env" }
func (c *probeCmd) Args() string         { return "" }
func (c *probeCmd) Parse([]string) error { return nil }
func (c *probeCmd) Run(e *Env) error     { return c.runner(e) }

func TestRun_injectedRuntimeAndSources_reachTheRunner(t *testing.T) {
	prev := registry
	defer func() { registry = prev }()
	provider.RegisterDefaultProviders()

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var asked int
	e, _, _ := testEnv()
	e.SetNewRuntime(func() (sandbox.Runtime, error) {
		asked++
		return sandbox.NewTestRuntime(func(context.Context, sandbox.Spec, io.Writer) int { return 0 }), nil
	})
	e.SetClock(func() time.Time { return at })
	e.SetIDs(func() string { return "id-1" })
	e.SetNames(func() string { return "fixed-name" })

	var created *run.Run
	registry = map[string]Command{"probe": &probeCmd{runner: func(e *Env) error {
		runner, err := e.Runner()
		if err != nil {
			return err
		}
		created, err = runner.Create(task.NewFrom(&task.Config{
			Source: task.Source{LocalPath: testutil.GitRepo(t, nil)},
		}, task.NewGlobal()))
		return err
	}}}

	err := Run(e, []string{"--datadir", t.TempDir(), "probe"})

	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, asked, 1)
	assert.Eq(t, created.ID, "id-1")
	assert.Eq(t, created.Name, "fixed-name")
	assert.True(t, created.CreatedAt.Equal(at))
	assert.True(t, e.Now().Equal(at))
	assert.Eq(t, e.NewID(), "id-1")
}

func TestEnv_defaultSources(t *testing.T) {
	e, _, _ := testEnv()

	assert.False(t, e.Now().IsZero())
	first, second := e.NewID(), e.NewID()
	assert.NotZero(t, first)
	assert.True(t, first != second)
}

func noEnv(string) string { return "" }

func fromMap(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func TestParseGlobalFlags_environmentDefaults(t *testing.T) {
	t.Parallel()

	env := fromMap(map[string]string{
		"DWOE_DATADIR":  "/env/data",
		"DWOE_RUNTIME":  "host",
		"DWOE_PROVIDER": "noop",
		"DWOE_LOGLEVEL": "error",
	})
	tests := []struct {
		name string
		args []string
		env  func(string) string
		want GlobalFlags
	}{
		{"nothing_set", nil, noEnv, GlobalFlags{dataDir: defaultDataDir(), runtime: "docker"}},
		{"from_environment", nil, env, GlobalFlags{
			dataDir: "/env/data", runtime: "host", provider: "noop", logLevel: logLevelParam(slog.LevelError),
		}},
		{
			"flags_win",
			[]string{"--datadir", "/flag", "--runtime", "docker", "--provider", "openai", "--loglevel", "debug"},
			env,
			GlobalFlags{dataDir: "/flag", runtime: "docker", provider: "openai", logLevel: logLevelParam(slog.LevelDebug)},
		},
		{"host_flag", []string{"--runtime", "host"}, noEnv, GlobalFlags{dataDir: defaultDataDir(), runtime: "host"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, _, err := parseGlobalFlags(tt.args, tt.env)
			assert.ErrVal(t, err).Nil().Fatal()
			if diff := cmp.Diff(tt.want, *got, cmp.AllowUnexported(GlobalFlags{})); diff != "" {
				t.Fatalf("flags mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseGlobalFlags_invalidValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		env     func(string) string
		wantErr string
	}{
		{"runtime_flag", []string{"--runtime", "podman"}, noEnv, `--runtime: unknown runtime "podman": use docker or host`},
		{"runtime_env", nil, fromMap(map[string]string{"DWOE_RUNTIME": "vm"}), `unknown runtime "vm"`},
		{"runtime_local", []string{"--runtime", "local"}, noEnv, `--runtime: unknown runtime "local": use docker or host`},
		{"runtime_test", []string{"--runtime", "test"}, noEnv, `--runtime: unknown runtime "test": use docker or host`},
		{"provider_flag", []string{"--provider", "nobody"}, noEnv, "unknown provider name: nobody"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := parseGlobalFlags(tt.args, tt.env)
			assert.ErrVal(t, err).Contains(tt.wantErr).Fatal()
		})
	}
}

func TestEnv_useTestSources(t *testing.T) {
	t.Parallel()

	t.Run("clock_ids_and_names", func(t *testing.T) {
		t.Parallel()
		dataDir := filepath.Join(t.TempDir(), "data")
		newEnv := func() *Env {
			e, _, _ := testEnv()
			e.SetGetenv(fromMap(map[string]string{
				"DWOE_TEST_CLOCK": "2026-01-01T12:00:00Z",
				"DWOE_TEST_SEED":  "1",
			}))
			assert.ErrVal(t, e.useTestSources(dataDir)).Nil().Fatal()
			return e
		}

		first := newEnv()
		assert.True(t, first.Now().Equal(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)))
		assert.Eq(t, first.NewID(), "00000001-0000-4000-8000-000000000000")
		assert.Eq(t, first.NewID(), "00000002-0000-4000-8000-000000000000")
		name := first.newName()

		second := newEnv()
		assert.Eq(t, second.NewID(), "00000003-0000-4000-8000-000000000000")
		assert.Eq(t, second.newName(), name)
	})

	t.Run("unset_changes_nothing", func(t *testing.T) {
		t.Parallel()
		e, _, _ := testEnv()
		e.SetGetenv(noEnv)
		assert.ErrVal(t, e.useTestSources(t.TempDir())).Nil().Fatal()
		assert.True(t, e.now == nil && e.newID == nil && e.newName == nil)
	})

	for name, env := range map[string]map[string]string{
		"bad_clock": {"DWOE_TEST_CLOCK": "noon"},
		"bad_seed":  {"DWOE_TEST_SEED": "x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, _, _ := testEnv()
			e.SetGetenv(fromMap(env))
			assert.ErrVal(t, e.useTestSources(t.TempDir())).NotNil().Fatal()
		})
	}
}
