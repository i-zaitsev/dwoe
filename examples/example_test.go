// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package examples_test runs the example projects of testdata with the dwoe
// binary and compares what it prints. The agent is the noop provider on the
// host runtime, so no Docker and no model are needed. The test mode of dwoe
// fixes the clock, the IDs and the names.
//
// Every example works in out/<project>: the commands run in
// out/<project>/project, a copy of testdata/<project>, and the data directory
// of dwoe is out/<project>/data. The folder is kept after the run for
// inspection. DWOE_EXAMPLES_OUT names another folder than out.
package examples_test

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// bin is the dwoe binary that the examples call.
var bin string

// TestMain builds dwoe from this tree, unless DWOE_BIN names a binary.
func TestMain(m *testing.M) {
	os.Exit(func() int {
		bin = os.Getenv("DWOE_BIN")
		if bin != "" {
			return m.Run()
		}
		dir, err := os.MkdirTemp("", "dwoe-bin-*")
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer func() { _ = os.RemoveAll(dir) }()
		bin = filepath.Join(dir, "dwoe")
		if out, errBuild := exec.Command("go", "build", "-o", bin, "../cmd/dwoe").CombinedOutput(); errBuild != nil {
			_, _ = fmt.Fprintf(os.Stderr, "build dwoe: %v\n%s", errBuild, out)
			return 1
		}
		return m.Run()
	}())
}

func Example_fireQuickstart() {
	x := newExample("01-fire-quickstart")

	x.dwoe("fire", "--repo", "./src", "--work", "task.md")
	x.dwoe("list")
	x.dwoe("sync")
	x.dwoe("logs", "00000001")
	// Output:
	// $ dwoe fire --repo ./src --work task.md
	// Started workspace: witty-crisp-shark
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: b6705c3 of <out>/01-fire-quickstart/project/src
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// $ dwoe list
	// NAME               ID        STATUS     RUNTIME  EXIT     CREATED              STARTED              FINISHED
	// witty-crisp-shark  00000001  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
	// $ dwoe sync
	// Synced 1 workspace(s):
	//   witty-crisp-shark        completed
	// $ dwoe logs 00000001
	// noop agent: Follow the instructions in /task/task.md
	// noop agent: committed NOOP.md
}

func Example_singleTask() {
	x := newExample("02-single-task")

	x.dwoe("run", "task.yaml")
	x.dwoe("status", "go-hello")
	x.dwoe("inspect", "go-hello")
	// Output:
	// $ dwoe run task.yaml
	// Workspace started: go-hello
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: ab343ef of <out>/02-single-task/project/repo
	// - Status: running
	// - Path: <out>/02-single-task/data/workspaces/00000001-0000-4000-8000-000000000000
	// noop agent: Follow the instructions in /task/prompt.md
	// noop agent: committed NOOP.md
	// Workspace go-hello: completed (exit code 0)
	// $ dwoe status go-hello
	// Name:     go-hello
	// ID:       00000001-0000-4000-8000-000000000000
	// Status:   completed
	// Created:  2026-01-01 12:00:00
	// Started:  2026-01-01 12:00:00
	// Finished: 2026-01-01 12:00:00
	// Exit:     success
	// $ dwoe inspect go-hello
	// Name:       go-hello
	// ID:         00000001-0000-4000-8000-000000000000
	// Status:     completed
	// BasePath:   <out>/02-single-task/data/workspaces/00000001-0000-4000-8000-000000000000
	// Sandbox:    (none)
	// Runtime:    host
	// Created:    2026-01-01 12:00:00
	// Started:    2026-01-01 12:00:00
	// Finished:   2026-01-01 12:00:00
}

func Example_pythonTask() {
	x := newExample("03-python-task")

	x.dwoe("run", "--detach", "task.yaml")
	x.dwoe("list")
	x.dwoe("sync")
	x.dwoe("logs", "python-calc")
	// Output:
	// $ dwoe run --detach task.yaml
	// Workspace started: python-calc
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: b6705c3 of <out>/03-python-task/project/repo
	// - Status: running
	// - Path: <out>/03-python-task/data/workspaces/00000001-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// $ dwoe list
	// NAME         ID        STATUS     RUNTIME  EXIT     CREATED              STARTED              FINISHED
	// python-calc  00000001  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
	// $ dwoe sync
	// Synced 1 workspace(s):
	//   python-calc              completed
	// $ dwoe logs python-calc
	// noop agent: Follow the instructions in /task/prompt.md
	// noop agent: committed NOOP.md
}

func Example_batchParallel() {
	x := newExample("04-batch-parallel")

	x.dwoe("batch", ".")
	x.dwoe("list")
	x.dwoe("patches", "--batch", "00000004-0000-4000-8000-000000000000")
	x.dwoe("patches", "--batch", "00000004-0000-4000-8000-000000000000", "--dir", "./mail", "--mbox")
	// Unordered output:
	// $ dwoe batch .
	// batch: discovered 3 task(s) in .
	// Workspace started: witty-crisp-shark
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: 5242852 of <out>/04-batch-parallel/project/repo
	// - Status: running
	// - Path: <out>/04-batch-parallel/data/workspaces/00000001-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// Workspace started: tough-hardy-stork
	// - ID: 00000002-0000-4000-8000-000000000000
	// - Starts from: 5242852 of <out>/04-batch-parallel/project/repo
	// - Status: running
	// - Path: <out>/04-batch-parallel/data/workspaces/00000002-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000002-0000-4000-8000-000000000000
	// Workspace started: super-crisp-lobster
	// - ID: 00000003-0000-4000-8000-000000000000
	// - Starts from: 5242852 of <out>/04-batch-parallel/project/repo
	// - Status: running
	// - Path: <out>/04-batch-parallel/data/workspaces/00000003-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000003-0000-4000-8000-000000000000
	// Batch ID: 00000004-0000-4000-8000-000000000000
	//
	// Waiting for 3 workspace(s)...
	//   super-crisp-lobster      completed (exit 0)
	//   tough-hardy-stork        completed (exit 0)
	//   witty-crisp-shark        completed (exit 0)
	//
	// Summary: 3 total, 3 completed, 0 failed
	// $ dwoe list
	// NAME                 ID        STATUS     RUNTIME  EXIT     CREATED              STARTED              FINISHED
	// super-crisp-lobster  00000003  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
	// tough-hardy-stork    00000002  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
	// witty-crisp-shark    00000001  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
	// $ dwoe patches --batch 00000004-0000-4000-8000-000000000000
	// Patches of batch 00000004-0000-4000-8000-000000000000:
	//  witty-crisp-shark    task-greet.yaml   1 patch(es)
	//  tough-hardy-stork    task-math.yaml    1 patch(es)
	//  super-crisp-lobster  task-reverse.yaml 1 patch(es)
	//
	// Wrote 3 of 3 into patches
	// Only commits are exported. For files that were not committed: dwoe collect --batch 00000004-0000-4000-8000-000000000000
	// $ dwoe patches --batch 00000004-0000-4000-8000-000000000000 --dir ./mail --mbox
	// Patches of batch 00000004-0000-4000-8000-000000000000:
	//  witty-crisp-shark    task-greet.yaml   1 patch(es)
	//  tough-hardy-stork    task-math.yaml    1 patch(es)
	//  super-crisp-lobster  task-reverse.yaml 1 patch(es)
	//
	// Wrote 3 of 3 into ./mail
	// Only commits are exported. For files that were not committed: dwoe collect --batch 00000004-0000-4000-8000-000000000000
}

func Example_patches() {
	x := newExample("05-collect-patches")

	x.dwoe("run", "-d", "task.yaml")
	x.dwoe("patches", "slugify")
	x.dwoe("patches", "--mbox", "slugify")
	x.git("repo", "-c", "user.name=Owner", "-c", "user.email=owner@test.dev", "am", "../patches/slugify.mbox")
	x.git("repo", "log", "--format=%s")
	// Output:
	// $ dwoe run -d task.yaml
	// Workspace started: slugify
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: 48b65b2 of <out>/05-collect-patches/project/repo
	// - Status: running
	// - Path: <out>/05-collect-patches/data/workspaces/00000001-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// $ dwoe patches slugify
	// Wrote 1 patch(es) of slugify to patches/slugify
	// Apply with: git am patches/slugify/*.patch
	// Only commits are exported. For files that were not committed: dwoe collect slugify
	// $ dwoe patches --mbox slugify
	// Wrote 1 patch(es) of slugify to patches/slugify.mbox
	// Apply with: git am patches/slugify.mbox
	// Only commits are exported. For files that were not committed: dwoe collect slugify
	// $ git -c user.name=Owner -c user.email=owner@test.dev am ../patches/slugify.mbox
	// Applying: noop: record the prompt
	// $ git log --format=%s
	// noop: record the prompt
	// Initial commit
}

func Example_batchAndMerge() {
	x := newExample("06-batch-and-merge")

	x.dwoe("batch", ".")
	x.dwoe("patches", "--batch", "00000003-0000-4000-8000-000000000000", "--dir", "./repo/patches")
	x.git("repo", "add", "patches")
	x.git("repo", "-c", "user.name=Owner", "-c", "user.email=owner@test.dev", "commit", "--quiet", "-m", "Add the patches of the batch")
	x.maskHead("repo")
	x.dwoe("fire", "--repo", "./repo", "--batch", "00000003-0000-4000-8000-000000000000", "--do", "Apply the patches and commit the merged result.")
	x.dwoe("patches", "--batch", "00000003-0000-4000-8000-000000000000", "--dir", "./merged")
	// Unordered output:
	// $ dwoe batch .
	// batch: discovered 2 task(s) in .
	// Workspace started: witty-crisp-shark
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: 782b8a6 of <out>/06-batch-and-merge/project/repo
	// - Status: running
	// - Path: <out>/06-batch-and-merge/data/workspaces/00000001-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// Workspace started: tough-hardy-stork
	// - ID: 00000002-0000-4000-8000-000000000000
	// - Starts from: 782b8a6 of <out>/06-batch-and-merge/project/repo
	// - Status: running
	// - Path: <out>/06-batch-and-merge/data/workspaces/00000002-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000002-0000-4000-8000-000000000000
	// Batch ID: 00000003-0000-4000-8000-000000000000
	//
	// Waiting for 2 workspace(s)...
	//   tough-hardy-stork        completed (exit 0)
	//   witty-crisp-shark        completed (exit 0)
	//
	// Summary: 2 total, 2 completed, 0 failed
	// $ dwoe patches --batch 00000003-0000-4000-8000-000000000000 --dir ./repo/patches
	// Patches of batch 00000003-0000-4000-8000-000000000000:
	//  witty-crisp-shark  task-api.yaml 1 patch(es)
	//  tough-hardy-stork  task-cli.yaml 1 patch(es)
	//
	// Wrote 2 of 2 into ./repo/patches
	// Only commits are exported. For files that were not committed: dwoe collect --batch 00000003-0000-4000-8000-000000000000
	// $ git add patches
	// $ git -c user.name=Owner -c user.email=owner@test.dev commit --quiet -m Add the patches of the batch
	// $ dwoe fire --repo ./repo --batch 00000003-0000-4000-8000-000000000000 --do Apply the patches and commit the merged result.
	// Started workspace: super-crisp-lobster
	// - ID: 00000004-0000-4000-8000-000000000000
	// - Starts from: <sha> of <out>/06-batch-and-merge/project/repo
	// - Batch: 00000003-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000004-0000-4000-8000-000000000000
	// $ dwoe patches --batch 00000003-0000-4000-8000-000000000000 --dir ./merged
	// Patches of batch 00000003-0000-4000-8000-000000000000:
	//  witty-crisp-shark    task-api.yaml 1 patch(es)
	//  tough-hardy-stork    task-cli.yaml 1 patch(es)
	//  super-crisp-lobster  -             1 patch(es)
	//
	// Wrote 3 of 3 into ./merged
	// Only commits are exported. For files that were not committed: dwoe collect --batch 00000003-0000-4000-8000-000000000000
}

func Example_customPrompt() {
	x := newExample("07-custom-prompt")

	x.dwoe("create", "task.yaml")
	x.dwoe("status", "custom-prompt")
	x.dwoe("start", "custom-prompt")
	x.dwoe("sync")
	x.dwoe("logs", "custom-prompt")
	// Output:
	// $ dwoe create task.yaml
	// Workspace created: custom-prompt
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: 2cebe06 of <out>/07-custom-prompt/project/repo
	// - Status: pending
	// - Path: <out>/07-custom-prompt/data/workspaces/00000001-0000-4000-8000-000000000000
	// Run 'dwoe start custom-prompt' to start the task.
	// $ dwoe status custom-prompt
	// Name:     custom-prompt
	// ID:       00000001-0000-4000-8000-000000000000
	// Status:   pending
	// Created:  2026-01-01 12:00:00
	// Started:
	// Finished:
	// Exit:     pending
	// $ dwoe start custom-prompt
	// Started workspace: custom-prompt
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Status: running
	// $ dwoe sync
	// Synced 1 workspace(s):
	//   custom-prompt            completed
	// $ dwoe logs custom-prompt
	// noop agent: You are working on a Go CLI tool. Read main.go to understand the current code. Add a --name flag that customizes the greeting. Add tests. Run go test ./... and commit.
	//
	// noop agent: committed NOOP.md
}

func Example_collectFiles() {
	x := newExample("08-collect-files")

	x.dwoe("fire", "--do", "write a spec")
	x.dwoe("collect", "00000001")
	x.ls("witty-crisp-shark")
	x.dwoe("collect", "00000001")
	// Output:
	// $ dwoe fire --do write a spec
	// Started workspace: witty-crisp-shark
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: b51b6fc
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// $ dwoe collect 00000001
	// Copied 1 file(s) of witty-crisp-shark to ./witty-crisp-shark
	// $ ls -A witty-crisp-shark
	// NOOP.md
	// $ dwoe collect 00000001
	// error: collect: ./witty-crisp-shark exists. Nothing written. Move it away or pass --dir.
	// (exit status 1)
}

func Example_refine() {
	x := newExampleIn("02-single-task", "refine")

	x.dwoe("run", "--detach", "task.yaml")
	x.dwoe("refine", "--do", "Explain the change in a comment.", "-D", "go-hello")
	x.dwoe("sync")
	x.dwoe("inspect", "00000002")
	x.dwoe("logs", "00000002")
	x.dwoe("list")
	// Output:
	// $ dwoe run --detach task.yaml
	// Workspace started: go-hello
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: ab343ef of <out>/refine/project/repo
	// - Status: running
	// - Path: <out>/refine/data/workspaces/00000001-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// $ dwoe refine --do Explain the change in a comment. -D go-hello
	// Refining workspace: go-hello-1
	// - ID: 00000002-0000-4000-8000-000000000000
	// - Parent: go-hello
	// - Continues from: 623cefa of go-hello (1 commit since its start)
	// - Status: running
	// - Path: <out>/refine/data/workspaces/00000002-0000-4000-8000-000000000000
	// View logs: dwoe logs 00000002-0000-4000-8000-000000000000
	// $ dwoe sync
	// Synced 1 workspace(s):
	//   go-hello-1               completed
	// $ dwoe inspect 00000002
	// Name:       go-hello-1
	// ID:         00000002-0000-4000-8000-000000000000
	// Status:     completed
	// Parent:     00000001-0000-4000-8000-000000000000
	// BasePath:   <out>/refine/data/workspaces/00000002-0000-4000-8000-000000000000
	// Sandbox:    (none)
	// Runtime:    host
	// Created:    2026-01-01 12:00:00
	// Started:    2026-01-01 12:00:00
	// Finished:   2026-01-01 12:00:00
	// $ dwoe logs 00000002
	// noop agent: Explain the change in a comment.
	// noop agent: committed NOOP.md
	// $ dwoe list
	// NAME        ID        STATUS     RUNTIME  EXIT     CREATED              STARTED              FINISHED
	// go-hello    00000001  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
	// go-hello-1  00000002  completed  host     success  2026-01-01 12:00:00  2026-01-01 12:00:00  2026-01-01 12:00:00
}

func Example_housekeeping() {
	x := newExampleIn("01-fire-quickstart", "housekeeping")

	x.dwoe("list")
	x.dwoe("fire", "--repo", "./src", "--do", "say ok")
	x.dwoe("status", "no-such-workspace")
	x.dwoe("status", "")
	x.dwoe("destroy", "00000001")
	x.dwoe("fire", "--repo", "./src", "--do", "say ok again")
	x.dwoe("destroy", "--all")
	x.dwoe("destroy", "--all", "--force")
	x.dwoe("list")
	// Output:
	// $ dwoe list
	// No workspaces found.
	// $ dwoe fire --repo ./src --do say ok
	// Started workspace: witty-crisp-shark
	// - ID: 00000001-0000-4000-8000-000000000000
	// - Starts from: b6705c3 of <out>/housekeeping/project/src
	// View logs: dwoe logs 00000001-0000-4000-8000-000000000000
	// $ dwoe status no-such-workspace
	// error: status: no-such-workspace: not found
	// (exit status 1)
	// $ dwoe status
	// error: status: empty name or ID: not found
	// (exit status 1)
	// $ dwoe destroy 00000001
	// Destroying workspace: witty-crisp-shark
	// Workspace destroyed.
	// $ dwoe fire --repo ./src --do say ok again
	// Started workspace: witty-crisp-shark
	// - ID: 00000002-0000-4000-8000-000000000000
	// - Starts from: b6705c3 of <out>/housekeeping/project/src
	// View logs: dwoe logs 00000002-0000-4000-8000-000000000000
	// $ dwoe destroy --all
	// error: destroy: --all: missing argument: --force
	// (exit status 1)
	// $ dwoe destroy --all --force
	// Destroying workspace: witty-crisp-shark
	// Workspace destroyed.
	// $ dwoe list
	// No workspaces found.
}

// example is one project of testdata in its output folder:
//   - the copy of the project in dir,
//   - and the data directory of dwoe next to it.
type example struct {
	root string
	dir  string
	data string
	shas []string
}

// newExample makes a fresh out/<project> with a copy of testdata/<project> in
// its folder project.
func newExample(project string) *example {
	return newExampleIn(project, project)
}

// newExampleIn is newExample with the output folder out/<folder>, for a
// second flow on the same project.
func newExampleIn(project, folder string) *example {
	out := os.Getenv("DWOE_EXAMPLES_OUT")
	if out == "" {
		out = "out"
	}
	check(os.MkdirAll(out, 0o755))
	out, err := filepath.EvalSymlinks(out)
	check(err)
	out, err = filepath.Abs(out)
	check(err)

	x := &example{root: out}
	base := filepath.Join(out, folder)
	x.dir = filepath.Join(base, "project")
	x.data = filepath.Join(base, "data")
	check(os.RemoveAll(base))

	src := filepath.Join("testdata", project)
	check(filepath.WalkDir(src, func(path string, d fs.DirEntry, errWalk error) error {
		if errWalk != nil {
			return errWalk
		}
		rel, errRel := filepath.Rel(src, path)
		if errRel != nil {
			return errRel
		}
		target := filepath.Join(x.dir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, errRead := os.ReadFile(path)
		if errRead != nil {
			return errRead
		}
		return os.WriteFile(target, data, 0o644)
	}))
	for _, sub := range []string{"src", "repo"} {
		if _, errStat := os.Stat(filepath.Join(x.dir, sub)); errStat == nil {
			x.commitAll(sub)
		}
	}
	return x
}

// commitAll makes the folder sub of the project a repository with all its
// files in one commit, with a fixed author and date, so that its hash is the
// same on every run.
func (x *example) commitAll(sub string) {
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch", "main"},
		{"add", "--all"},
		{"-c", "user.name=Owner", "-c", "user.email=owner@test.dev", "commit", "--quiet", "-m", "Initial commit"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = filepath.Join(x.dir, sub)
		cmd.Env = []string{
			"PATH=" + os.Getenv("PATH"),
			"GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_DATE=2026-01-01T12:00:00Z",
			"GIT_COMMITTER_DATE=2026-01-01T12:00:00Z",
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
		}
	}
}

// dwoe runs the binary in the project folder and prints the command line, its
// output and a non-zero exit code. The output folder is printed as <out>.
func (x *example) dwoe(args ...string) {
	x.show("dwoe", args, x.command(args...))
}

// command returns the binary with args, set up to run in the project folder
// with the data directory of the example, the host runtime, the noop
// provider and the test mode.
func (x *example) command(args ...string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.Dir = x.dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + filepath.Join(x.root, "home"),
		"TMPDIR=" + os.TempDir(),
		"TZ=UTC",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"DWOE_DATADIR=" + x.data,
		"DWOE_RUNTIME=host",
		"DWOE_PROVIDER=noop",
		"DWOE_LOGLEVEL=error",
		"DWOE_TEST_CLOCK=2026-01-01T12:00:00Z",
		"DWOE_TEST_SEED=1",
		"GIT_AUTHOR_DATE=2026-01-01T12:00:00Z",
		"GIT_COMMITTER_DATE=2026-01-01T12:00:00Z",
	}
	return cmd
}

// git runs git in the folder sub of the project and prints like dwoe.
func (x *example) git(sub string, args ...string) {
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(x.dir, sub)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1"}
	x.show("git", args, cmd)
}

// maskHead makes the head commit of the repository in the folder sub show as
// <sha>, for a commit without a fixed date whose hash differs on every run.
func (x *example) maskHead(sub string) {
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = filepath.Join(x.dir, sub)
	out, err := cmd.Output()
	check(err)
	x.shas = append(x.shas, strings.TrimSpace(string(out)))
}

// ls lists the entries of the folder sub of the project, hidden ones too.
func (x *example) ls(sub string) {
	args := []string{"-A", sub}
	cmd := exec.Command("ls", args...)
	cmd.Dir = x.dir
	x.show("ls", args, cmd)
}

// show runs cmd and prints its command line, its output and a failure.
// The output folder is printed as <out>, and spaces at line ends are dropped,
// because an Output comment in example tests cannot hold them.
func (x *example) show(name string, args []string, cmd *exec.Cmd) {
	out, err := cmd.CombinedOutput()
	text := x.stripRoot(string(out))
	lines := strings.Split(formatOutput(name, args, text), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	fmt.Print(strings.Join(lines, "\n"))
	if err != nil {
		fmt.Printf("(%v)\n", err)
	}
}

func (x *example) stripRoot(text string) string {
	text = strings.ReplaceAll(text, x.root, "<out>")
	for _, sha := range x.shas {
		text = strings.ReplaceAll(text, sha, "<sha>")
		text = strings.ReplaceAll(text, sha[:7], "<sha>")
	}
	return text
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func formatOutput(name string, args []string, output string) string {
	return fmt.Sprintf("$ %s %s\n%s", name, strings.Join(args, " "), output)
}
