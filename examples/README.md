# Examples

Each example demonstrates a different way to use `dwoe`.

> Note that the folder uses [Go testable examples](https://go.dev/blog/examples) and can be executed with `go test`.

## Usage Examples

* The example projects are in `testdata`
* Before the first command, the test makes the source folder of a project (`repo` or `src`) a git repository with one commit
* Each one has a test in `example_test.go`
* The test runs the commands with the `dwoe` binary and checks what they print

| # | Directory                      | Test                               | What it shows                                  |
|---|--------------------------------|------------------------------------|------------------------------------------------|
| 1 | `testdata/01-fire-quickstart/` | `Example_fireQuickstart`           | Quickest start: one command, minimal config    |
| 2 | `testdata/02-single-task/`     | `Example_singleTask`               | Full task.yaml config with a Go project        |
| 3 | `testdata/03-python-task/`     | `Example_pythonTask`               | Detached run, then `sync`                      |
| 4 | `testdata/04-batch-parallel/`  | `Example_batchParallel`            | Three tasks in parallel, exported as patches   |
| 5 | `testdata/05-collect-patches/` | `Example_patches`                  | Patch files or mbox, applied with git am       |
| 6 | `testdata/06-batch-and-merge/` | `Example_batchAndMerge`            | Parallel tasks, committed patches, then merge  |
| 7 | `testdata/07-custom-prompt/`   | `Example_customPrompt`             | Inline prompt, `create` and `start`            |
| 8 | `testdata/08-collect-files/`   | `Example_collectFiles`             | A run without a source, its files collected    |
| 9 | `testdata/09-codex/`           | (none: needs Docker and a key)     | OpenAI Codex provider, see below               |

More flows on the same projects:

* `Example_refine`: continue a finished workspace with a new prompt
* `Example_housekeeping`: `destroy`, and errors for unknown names
* `TestWeb_servesTheDataOfARun`: the dashboard pages and the API

## Running the Tests

```bash
go test ./examples/
go test -v -run Example_batchParallel ./examples/
```

* No Docker and no token are needed
* The tests build `dwoe` from this tree, or use the binary set with `DWOE_BIN`
* `DWOE_RUNTIME=host` runs the agent command on the host until it ends
* `DWOE_PROVIDER=noop` makes the agent print its prompt and commit one file
* `DWOE_TEST_CLOCK` and `DWOE_TEST_SEED` fix the time, the IDs, and the names

Each test works in `out/<name>`, which is ignored by Git:

* `project` is a copy of the example
* `data` is the data directory
* The folders stay after the run

```bash
dwoe --datadir examples/out/04-batch-parallel/data list
dwoe --datadir examples/out/04-batch-parallel/data web
```

## Running With a Real Agent

Prerequisites:

* Docker running locally
* A Claude Code OAuth token from `claude setup-token`
* Agent images built from `docker` with `make images`, or any custom image with a compatible entrypoint

A local source must be a git repository with a commit, and the sources of the examples are plain folders.
Copy the example and commit its source first, as the tests do:

```bash
export CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-...
cp -R examples/testdata/02-single-task /tmp/02-single-task
cd /tmp/02-single-task
git -C repo init --quiet
git -C repo add --all
git -C repo commit --quiet -m "Initial commit"
dwoe run task.yaml
```

The OpenAI Codex example in `testdata/09-codex` is prepared the same way, uses the same images and only needs an
OpenAI key:

```bash
export OPENAI_API_KEY=sk-...
```

## Workspace Layout

When `dwoe` starts a task, it creates a workspace under `~/.dwoe/workspaces/{id}/`:

```
{id}/
├── config.yaml             # saved task config
├── task                    # the prompt and spec file of the task
│   └── prompt.md
├── files                   # (ro) what is mounted for the agent, by its path in the container
│   ├── home/agent/.claude
│   │   ├── CLAUDE.md       # the guidelines of dwoe
│   │   └── settings.json   # Claude Code permissions
│   ├── home/agent/.codex
│   │   └── AGENTS.md       # the same guidelines for Codex
│   └── task
│       └── prompt.md       # /task/prompt.md
├── logs
│   ├── agent               # /logs in the container
│   │   ├── container.log
│   │   └── exit_code
│   └── proxy               # /var/log/squid in the proxy container
│       └── access.log
├── proxy
│   ├── allowlist.txt       # (ro) /etc/squid/allowlist.txt
│   └── squid.conf          # (ro) /etc/squid/squid.conf
└── workspace               # /workspace in the container: a clone of the source
    ├── PROGRESS.md
    ├── go.mod
    └── main.go
```

The location of workspaces can be changed with the `--datadir` flag.

## Commands: `run` vs `fire`

* `fire` is the quick entry point: an optional repo (`--repo`, without it the workspace starts empty) and a task file (`--work`) or an inline prompt (`--do`)
* `run` takes a full `task.yaml` for complete control over image, model, resources, proxy, and environment

## Resuming a Task

* By default, every `dwoe run` creates a fresh workspace
* Add `continue_policy: resume` to the task config to resume a previous workspace instead

```yaml
name: my-task
continue_policy: resume
source:
  local_path: ./repo
```

* With `resume`, `dwoe run` finds the existing workspace by name and relaunches fresh containers on the same filesystem
* If no workspace with that name exists, the command fails
* The `restart` policy always creates a new workspace, even when one with the same name already exists (the default behavior)
