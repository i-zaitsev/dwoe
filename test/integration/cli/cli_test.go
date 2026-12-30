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

	srcDir := testutil.GitRepo(t, nil)
	batchDir := t.TempDir()
	writeBatchTaskYAML(t, batchDir, "alpha", basicImage, srcDir)
	writeBatchTaskYAML(t, batchDir, "beta", basicImage, srcDir)

	out := runCLI(t, cliArgs(dataDir, "batch", batchDir)...)

	assert.ContainsAll(t, out, "discovered 2 task(s)", "Batch ID:", "Summary: 2 total, 2 completed, 0 failed")
}

// Runs a task that produces commits inside the container. patches exports them
// as patch files and as an mbox file, and git am applies both forms on the
// start commit, which is the step that dwoe leaves to the user. collect copies
// the tree of the workspace without .git. A second call of each stops.
func TestCLI_PatchesAndCollectAfterRun(t *testing.T) {
	dataDir := t.TempDir()
	t.Cleanup(func() { destroyAll(t, dataDir) })

	src := testutil.GitRepo(t, map[string]string{"README.md": "source\n"})
	taskFile := writeTaskYAML(t, t.TempDir(), "collect-src", gitWorkImage, src)
	out := runCLI(t, cliArgs(dataDir, "run", taskFile)...)
	id := parseID(t, out)

	outDir := t.TempDir()
	out = runCLI(t, cliArgs(dataDir, "patches", "--dir", outDir, id)...)
	assert.ContainsAll(t, out, "Wrote 2 patch(es)", "Apply with: git am")
	patches, err := filepath.Glob(filepath.Join(outDir, "collect-src", "*.patch"))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Len(t, patches, 2)

	out = runCLI(t, cliArgs(dataDir, "patches", "--dir", outDir, "--mbox", id)...)
	assert.Contains(t, out, "Wrote 2 patch(es)")
	mbox := filepath.Join(outDir, "collect-src.mbox")

	for name, files := range map[string][]string{"patch_files": patches, "mbox": {mbox}} {
		target := cloneOf(t, src)
		gitIn(t, target, append([]string{"am"}, files...)...)
		assert.Eq(t, gitIn(t, target, "log", "--format=%s"), "Add tests\nAdd feature\ninitial\n")
		t.Log("applied", name)
	}

	filesDir := t.TempDir()
	out = runCLI(t, cliArgs(dataDir, "collect", "--dir", filesDir, id)...)
	assert.Contains(t, out, "Copied 3 file(s) of collect-src")
	copied := filepath.Join(filesDir, "collect-src")
	entries, err := os.ReadDir(copied)
	assert.ErrVal(t, err).Nil().Fatal()
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	assert.NoDiff(t, []string{"README.md", "feature.go", "feature_test.go"}, names)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "patches", args: []string{"patches", "--dir", outDir, id}, want: "exists. Nothing written."},
		{name: "patches_mbox", args: []string{"patches", "--dir", outDir, "--mbox", id}, want: "exists. Nothing written."},
		{name: "collect", args: []string{"collect", "--dir", filesDir, id}, want: "exists. Nothing written."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Contains(t, runCLIFail(t, cliArgs(dataDir, tt.args...)...), tt.want)
		})
	}
}

// cloneOf returns a clone of the repository src, at its commit, to apply
// patches to.
func cloneOf(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "clone", "--quiet", src, ".")
	gitIn(t, dir, "config", "user.name", "Test")
	gitIn(t, dir, "config", "user.email", "test@test.dev")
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
