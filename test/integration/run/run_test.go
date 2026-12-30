// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build integration

package run_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/docker"
	"github.com/i-zaitsev/dwoe/internal/log"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/state"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

const basicImage = "dwoe-integration-test:latest"

var testLogs bytes.Buffer
var testClient *docker.Client

func fatal(err error) {
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

func TestMain(m *testing.M) {
	var code int
	func() {
		opts := log.DefaultOpts()
		opts.Writer = &testLogs
		log.Setup(opts)

		provider.RegisterDefaultProviders()

		client, err := docker.NewClient()
		fatal(err)

		testClient = client
		defer testClient.Close()

		ctx := context.Background()
		fatal(testClient.Ping(ctx))
		fatal(testClient.BuildImage(ctx, "../testdata/Dockerfile.basic", basicImage, os.Stderr))

		code = m.Run()
	}()
	os.Exit(code)
}

func newRunner(t *testing.T) (*run.Runner, *state.Store) {
	t.Helper()
	dataDir := t.TempDir()
	store := state.NewStore(dataDir)
	return run.NewRunner(dataDir, store, docker.NewRuntime(testClient)), store
}

func TestRunner_Lifecycle(t *testing.T) {
	ctx := context.Background()
	runner, store := newRunner(t)

	cfg := testConfig(t)

	ws, err := runner.Create(cfg)
	assert.ErrVal(t, err).Nil().Fatal()
	if ws.Status != "pending" {
		t.Fatalf("workspace status is not pending, got: %s", ws.Status)
	}
	if !testutil.FileExists(ws.BasePath) {
		t.Fatalf("workspace base path does not exist: %s", ws.BasePath)
	}
	if !testutil.FileExists(filepath.Join(ws.Dir().Work(), "hello.txt")) {
		t.Fatal("hello.txt is not in the workspace")
	}
	if testutil.FileExists(filepath.Join(ws.Dir().Work(), "CLAUDE.md")) {
		t.Fatal("dwoe wrote CLAUDE.md into the workspace")
	}

	assert.ErrVal(t, runner.Start(ctx, ws.ID)).Nil().Fatal()

	rec, err := store.Load(ws.ID)
	assert.ErrVal(t, err).Nil().Fatal()
	if rec.Status != "running" {
		t.Fatalf("workspace status is not running, got: %s", rec.Status)
	}
	if rec.Sandbox == "" {
		t.Fatalf("running workspace has no sandbox name")
	}

	code, err := runner.Wait(ctx, ws.ID)
	assert.ErrVal(t, err).Nil().Fatal()
	if code != 0 {
		t.Fatalf("workspace exited with non-zero code: %d", code)
	}

	logs, err := runner.Logs(ctx, ws.ID, false)
	assert.ErrVal(t, err).Nil().Fatal()
	data, err := io.ReadAll(logs)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, logs.Close()).Nil().Fatal()
	assert.Contains(t, string(data), "test ok")

	done, err := runner.Get(ws.ID)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, done.Status, "completed")

	assert.ErrVal(t, runner.Destroy(ctx, ws.ID, run.DestroyOpts{KeepDir: false})).Nil().Fatal()
	_, err = runner.Get(ws.ID)
	assert.ErrVal(t, err).NotNil().Fatal()
}

func TestRunner_InvalidConfig(t *testing.T) {
	runner, _ := newRunner(t)
	_, err := runner.Create(&task.Config{})
	assert.ErrVal(t, err).NotNil().Fatal()
}

func TestRunner_DestroyCleanup(t *testing.T) {
	ctx := context.Background()
	runner, store := newRunner(t)

	ws, err := runner.Create(testConfig(t))
	assert.ErrVal(t, err).Nil().Fatal()

	assert.ErrVal(t, runner.Start(ctx, ws.ID)).Nil().Fatal()
	rec, err := store.Load(ws.ID)
	assert.ErrVal(t, err).Nil().Fatal()

	assert.ErrVal(t, runner.Destroy(ctx, ws.ID, run.DestroyOpts{})).Nil().Fatal()

	if testutil.FileExists(ws.BasePath) {
		t.Fatalf("workspace base path still exists: %s", ws.BasePath)
	}
	_, err = runner.Get(ws.ID)
	assert.ErrVal(t, err).NotNil().Fatal()
	_, err = docker.NewRuntime(testClient).Status(ctx, rec.Sandbox)
	assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
}

func testConfig(t *testing.T) *task.Config {
	t.Helper()
	return task.NewFrom(&task.Config{
		Name:        "integration-test-task",
		Description: "Integration test task",
		Source: task.Source{
			LocalPath: testutil.GitRepo(t, map[string]string{"hello.txt": "hi"}),
		},
		Agent: &task.Agent{
			Provider: provider.Provider{Model: "claude-sonnet-4-6"},
			Image:    basicImage,
			MaxTurns: 999,
			EnvVars:  nil,
			Permissions: []string{
				"Bash(ls)",
				"Read(SPEC.md)",
			},
		},
		Git: &task.GitUser{
			Name:  "Test User",
			Email: "test@test.com",
		},
		Network: task.Network{
			Proxy: task.Proxy{
				Port: 8080,
				AllowList: []string{
					"example.com",
					"*.go.dev",
				},
			},
		},
		Resources: &task.Resources{
			CPU:    "4",
			Memory: "8G",
		},
	}, task.NewGlobal())
}

func TestRuntime_Start_replacesFinishedSandbox(t *testing.T) {
	ctx := context.Background()
	rt := docker.NewRuntime(testClient)
	dir := t.TempDir()
	spec := sandbox.Spec{
		Name:    "inttest-restart",
		Image:   basicImage,
		WorkDir: filepath.Join(dir, "workspace"),
		LogDir:  filepath.Join(dir, "logs"),
		Scratch: dir,
		Network: sandbox.Network{Open: true},
	}
	testutil.MkdirAll(t, spec.WorkDir)
	testutil.MkdirAll(t, spec.LogDir)
	t.Cleanup(func() { _ = rt.Remove(ctx, spec.Name) })

	for range 2 {
		assert.ErrVal(t, rt.Start(ctx, spec)).Nil().Fatal()
		code, err := rt.Wait(ctx, spec.Name)
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, code, 0)
	}

	st, err := rt.Status(ctx, spec.Name)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, sandbox.Status{}, st)

	assert.ErrVal(t, rt.Remove(ctx, spec.Name)).Nil().Fatal()
	_, err = rt.Status(ctx, spec.Name)
	assert.ErrVal(t, err).Is(sandbox.ErrNotFound).Fatal()
	assert.ErrVal(t, rt.Remove(ctx, spec.Name)).Nil().Fatal()
}
