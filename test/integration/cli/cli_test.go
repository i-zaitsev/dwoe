// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build integration

// Package cli_test contains integration tests that exercise the dwoe CLI
// binary against real Docker containers. Each test builds and invokes the
// compiled binary, verifying end-to-end behavior of workspace commands.
package cli_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/docker"
	"github.com/i-zaitsev/dwoe/internal/log"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

const (
	basicImage   = "dwoe-cli-test-basic:latest"
	gitWorkImage = "dwoe-cli-test-gitwork:latest"
)

var binaryPath string

// Builds test Docker images and the CLI binary into a temp directory.
// An immediately invoked closure ensures defers clean up after m.Run returns but before os.Exit.
// The tests expect docker service is running.
func TestMain(m *testing.M) {
	var code int
	func() {
		opts := log.DefaultOpts()
		opts.Level = 8
		log.Setup(opts)

		ctx := context.Background()

		client, err := docker.NewClient()
		fatal(err)
		defer client.Close()

		fatal(client.Ping(ctx))
		fatal(client.BuildImage(ctx, "../testdata/Dockerfile.basic", basicImage, os.Stderr))
		fatal(client.BuildImage(ctx, "../testdata/Dockerfile.gitwork", gitWorkImage, os.Stderr))

		tmpDir, err := os.MkdirTemp("", "dwoe-cli-test-bin-*")
		fatal(err)
		defer func() {
			if errRemove := os.RemoveAll(tmpDir); errRemove != nil {
				_, _ = fmt.Fprintf(os.Stderr, "failed to delete the temp dir: %s", tmpDir)
			}
		}()

		binaryPath = filepath.Join(tmpDir, "dwoe")
		build := exec.Command("go", "build", "-o", binaryPath, "../../../cmd/dwoe")
		build.Stderr = os.Stderr
		fatal(build.Run())

		code = m.Run()
	}()
	os.Exit(code)
}

// Runs a task in attached mode and verifies that the workspace starts,
// produces expected output, completes, and exits with code 0.
func TestCLI_RunAttached(t *testing.T) {
	dataDir := t.TempDir()
	t.Cleanup(func() { destroyAll(t, dataDir) })

	taskFile := writeTaskYAML(t, t.TempDir(), "run-attached", basicImage, testutil.GitRepo(t, nil))
	out := runCLI(t, cliArgs(dataDir, "run", taskFile)...)

	assert.ContainsAll(t, out, "Workspace started:", "test ok", "completed", "exit code 0")
}

// Exercises the full workspace lifecycle through individual CLI commands:
// create (pending) → start (running) → status → stop → destroy → list (empty).
// Verifies the basic lifecycle of a workspace.
func TestCLI_CreateStartStopDestroy(t *testing.T) {
	dataDir := t.TempDir()
	t.Cleanup(func() { destroyAll(t, dataDir) })

	taskFile := writeTaskYAML(t, t.TempDir(), "lifecycle", basicImage, testutil.GitRepo(t, nil))

	out := runCLI(t, cliArgs(dataDir, "create", taskFile)...)
	assert.ContainsAll(t, out, "Workspace created:", "Status: pending")
	id := parseID(t, out)

	out = runCLI(t, cliArgs(dataDir, "start", id)...)
	assert.ContainsAll(t, out, "Started workspace:", "Status: running")

	out = runCLI(t, cliArgs(dataDir, "status", id)...)
	assert.ContainsAll(t, out, "Status:")

	out = runCLI(t, cliArgs(dataDir, "stop", "-f", id)...)
	assert.ContainsAll(t, out, "Workspace stopped.")

	out = runCLI(t, cliArgs(dataDir, "destroy", id)...)
	assert.ContainsAll(t, out, "Workspace destroyed.")

	out = runCLI(t, cliArgs(dataDir, "list")...)
	assert.ContainsAll(t, out, "No workspaces found.")
}

// Places two task files in a directory and runs them as a batch.
// Expects both tasks to be discovered and to complete successfully.
func TestCLI_Batch(t *testing.T) {
	dataDir := t.TempDir()
	t.Cleanup(func() { destroyAll(t, dataDir) })

	srcDir := t.TempDir()
	batchDir := t.TempDir()
	writeBatchTaskYAML(t, batchDir, "alpha", basicImage, srcDir)
	writeBatchTaskYAML(t, batchDir, "beta", basicImage, srcDir)

	out := runCLI(t, cliArgs(dataDir, "batch", batchDir)...)

	assert.ContainsAll(t, out, "discovered 2 task(s)", "Batch ID:", "Summary: 2 total, 2 completed, 0 failed")
}

// Runs a task that produces commits inside the container, collects them as
// patch files and as an mbox file, and applies both forms with git am, which
// is the step that dwoe leaves to the user.
func TestCLI_CollectAfterRun(t *testing.T) {
	dataDir := t.TempDir()
	t.Cleanup(func() { destroyAll(t, dataDir) })

	taskFile := writeTaskYAML(t, t.TempDir(), "collect-src", gitWorkImage, testutil.GitRepo(t, nil))
	out := runCLI(t, cliArgs(dataDir, "run", taskFile)...)
	id := parseID(t, out)

	outDir := t.TempDir()
	out = runCLI(t, cliArgs(dataDir, "collect", "--dir", outDir, id)...)
	assert.ContainsAll(t, out, "Collected 2 patch(es)", "Apply with: git am")
	patches, err := filepath.Glob(filepath.Join(outDir, "collect-src", "*.patch"))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, patches, 2)

	out = runCLI(t, cliArgs(dataDir, "collect", "--dir", outDir, "--mbox", id)...)
	assert.Contains(t, out, "Collected 2 patch(es)")
	mbox := filepath.Join(outDir, "collect-src.mbox")

	for name, files := range map[string][]string{"patch_files": patches, "mbox": {mbox}} {
		target := newRepo(t)
		gitIn(t, target, append([]string{"am"}, files...)...)
		assert.Contains(t, gitIn(t, target, "log", "--format=%s"), "Add tests")
		t.Log("applied", name)
	}
}

// newRepo returns a new repository with one commit, to apply patches to.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "--quiet", "--initial-branch", "main")
	gitIn(t, dir, "config", "user.name", "Test")
	gitIn(t, dir, "config", "user.email", "test@test.dev")
	gitIn(t, dir, "commit", "--quiet", "--allow-empty", "-m", "initial")
	return dir
}

// gitIn runs git in dir, without signing and hooks, and returns its output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "commit.gpgsign=false", "-c", "core.hooksPath=" + os.DevNull}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}
