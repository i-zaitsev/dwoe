# dwoe: dockerized autonomous coding agents

A simple CLI tool for running autonomous agents in isolated Docker containers.

> This is alpha version software developed for private use! Avoid using it for critical tasks or production setup!

## Requirements

- Go 1.25+
- Docker
- Git on the host

## Quick Start

1. Start the Docker daemon
2. Build example images (see [/docker](docker) folder) or bring a custom one
3. Export `CLAUDE_CODE_OAUTH_TOKEN` from `claude setup-token` or set up `OPENAI_API_KEY`
4. Build the binary and run
```bash
# create a binary in the local folder
make build
# or install system-wide
# make install
bin/dwoe fire --repo=/path/to/src --do="create a new package to format time"
# or start from an empty workspace, without a source
bin/dwoe fire --do="write a spec for a time formatter"
```

The `fire` command launches a container with a workspace of its own, and runs an agentic loop to implement the
requirements in the prompt. There is the `--work` flag to define a prompt file. Without `--repo`, the workspace
starts empty. See other sections for more commands. Check out the [examples](examples) folder to see more use cases.

## Sources and Names

* A local source must be a git repository with a commit. The worker gets a clone and sees the last commit, never
  uncommitted or untracked files.
* `dwoe refine` continues from the commits of the parent: what the parent did not commit is not carried over. The
  child gets a name of its own, the name of the parent with a `-N` suffix, for example `go-hello-1`.
* Run names and batch IDs use letters, digits, dot, underscore and dash, and have at most 40 characters.
* Do not open a workspace folder in a shell or an editor, because the agent wrote its git config there:
  `dwoe collect` gives a copy without it.

## Usage

```
> dwoe

Usage:
	dwoe [flags] <command> [args]

Flags:
	--datadir <dir>     Data directory (default: ~/.dwoe)
	--logfile <path>    Write JSON logs to file
	--loglevel <level>  Log level: debug, info, warn, error (default: warn)
	--logfmt <format>   Log format: text, json (default: json)
	--sourcedir <path>  Default source directory for tasks
	--model <model>     Default model for tasks
	--taskname <name>   Override workspace name
	--noproxy           Disable proxy container
	--provider <name>   Default provider for tasks: anthropic, openai, noop
	--runtime <name>    Where runs execute: docker (default), host

Commands:
  batch    <dir>                                                        Run all task files in parallel
  collect  [--dir DIR] <name|id> | --batch ID                           Copy the files of a run into a new folder
  create   <task.yaml>                                                  Create workspace from config
  destroy  <name|id>                                                    Remove workspace
  fire     [--repo <url|path>] --do <prompt> | --work <path> [flags]    Quick-start a workspace from a repo, or empty without one
  inspect  <name|id>                                                    Show detailed workspace info
  list     [--format FMT]                                               List workspaces
  logs     <name|id>                                                    Show workspace logs
  patches  [--dir DIR] [--mbox] <name|id> | --batch ID                  Write the commits of a run as patch files
  refine   <parent-name|id> --do <prompt> | --work <path>               Refine a completed workspace with a new prompt
  run      <task.yaml>                                                  Create and start workspace
  start    <name|id>                                                    Start existing workspace
  status   <name|id>                                                    Show workspace status
  stop     <name|id>                                                    Stop running workspace
  sync     [name|id]                                                    Record the outcome of finished workspaces
  version                                                               Show version
  web      [--addr HOST:PORT | --host HOST --port PORT] [--ui-dir DIR]  Start web dashboard
```

## Features

* Use `dwoe list` to show the list of running and finished workers.
* Use `dwoe inspect <name|id>` to get information about the worker.
* Use `dwoe sync` to record the outcome of workers that finished while nothing was attached to them, for example after `fire` or `run --detach`.
* The `list`, `status`, `inspect`, `logs`, `patches`, `collect`, and `web` commands only read the data directory. They work without Docker and never change a worker.
* The `refine` command syncs its own worker first, and declines one that is still running. `patches` and `collect` decline a worker that is still running.
* Use `dwoe patches <name|id>` to get the commits of a worker as patch files in a new folder `./patches/<name>`, or as one new file with `--mbox`. It exports commits only. An existing folder or file is never touched.
* The patches are never applied by `dwoe`: use `git am` to apply them to a repository.
* Use `dwoe collect <name|id>` to copy the files of a worker, committed or not, into a new folder `./<name>`. It runs no git and leaves out only `.git`, links and special files.
* `collect` deletes nothing: a copy that fails leaves what it copied, and a workspace without files gives an empty folder.
* Both take `--batch ID` for all workers of a batch, and `--dir DIR` for another output directory.

Which one to use:
* `patches` to continue a git repository with the commits of a worker
* `collect` for new files, for example after a run without a source, and whenever `patches` refuses

Each `dwoe fire|run` starts two containers:
* The one with the agentic loop implementing the task, and
* The proxy container that prevents arbitrary web requests.

The agent container has no direct route to the internet: only the proxy does. A network set with `network.name`
is reused if it exists, unless it has a route to the internet and the task runs with the proxy: such a run is refused.

There are a few [Docker files](docker) to build default agent containers. A custom container can be used instead.
See examples and [default config](/internal/task/defaults.go). Use YAML files and the `run` command to redefine the
image, or build the example images with `make images`.

Every agent image carries both agent CLIs, so the same image runs any provider: `dwoe-agent:latest` is the universal
default, with smaller `dwoe-agent:go|python|c|cpp` variants per language. See [docker/README.md](docker/README.md).

## Providers

The agent backend is selected with `agent.provider` in the task file, or `--provider` on
`dwoe fire`. Supported values are `anthropic` (default) and `openai`.

## Authentication

Credentials are passed through from the host environment; nothing is stored by `dwoe`.

| Provider    | Environment variable                             |
|-------------|--------------------------------------------------|
| `anthropic` | `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` |
| `openai`    | `CODEX_API_KEY` or `OPENAI_API_KEY`              |

Build a custom image to modify the entry point and provide the authentication credentials differently.

## Task file

Running a worker from a task file:

```bash
dwoe run task.yaml
```

The file format:
```yaml
name: my-task
source:
  local_path: ./repo        # a git repository with a commit, or repo: <url>
  prompt_file: ./prompt.md
agent:
  provider: anthropic
  image: dwoe-agent:go
  model: claude-sonnet-5
  max_turns: 10
  env_vars:
    CLAUDE_CODE_OAUTH_TOKEN: ${CLAUDE_CODE_OAUTH_TOKEN}
git:
  user_name: "dwoe-agent"
  user_email: "agent@dwoe.dev"
resources:
  cpu: "2"
  memory: "4G"
```

A run without a source has `source: {empty: true}` in place of `local_path` or `repo`.

## Web Dashboard

Use `dwoe web` to start a dashboard for monitoring workers, streaming logs, and viewing workspace status in the browser.

```bash
dwoe web --port 9090
dwoe web --host 0.0.0.0
dwoe web --addr 0.0.0.0:9090
```

The dashboard listens on `127.0.0.1:8080` by default. The flags `--host` and `--port` change one part, `--addr` sets
both and cannot be combined with them.

The dashboard is read-only: it shows what the workers wrote to the data directory and does not need Docker.

The dashboard is server-rendered HTML with htmx, served together with a JSON API under `/api/v1`.

Templates and static files are embedded in the binary. Use `--ui-dir pkg/hio/ui` to read them from disk instead.

## Examples

See [`examples/`](examples) for example projects covering quick start, single tasks, batch runs, patch export,
batch-and-merge workflows, custom prompts, and the files of a run without a source. Each one has a test that runs its
commands and checks the output.

> Note that the folder uses [Go testable examples](https://go.dev/blog/examples) and can be executed with `go test`.

## Runtimes and Running Without Docker or a Model

A runtime decides where the agent command of a run executes. `--runtime` and `DWOE_RUNTIME` take one of two values:

* `docker`, the default: the agent runs in a container, isolated from the host
* `host`: the agent command runs as a process on the host, in the workspace folder, as the user and with the
  environment of `dwoe`. There is no isolation, and any provider runs: this is at the user's own risk. Nothing is
  mounted, so the agent command of a real provider must be installed on the host

With the `noop` provider, the host runtime needs no Docker and no model, which suits trying out commands and tests.
`fire` prints the name of the new workspace, which `collect` takes:
```bash
dwoe --runtime host --provider noop fire --do "say ok"
dwoe collect <name>
```

`patches` and `collect` only read the data directory, so they work the same for runs of either runtime.

The `noop` provider prints its prompt and commits one file. Each run records the runtime that started it, and
`dwoe list` shows it in the column `RUNTIME`. The runtimes do not see the sandboxes of each other, so give host runs a
data directory of their own. The data directory, the runtime and the provider can also be set with `DWOE_DATADIR`,
`DWOE_RUNTIME` and `DWOE_PROVIDER`, and a flag option wins over the environment.

## Development

```bash
make test
make lint
make all
```

Run `make dev` to work on the dashboard. It starts `cmd/web` with Air hot reload and debug logging on `127.0.0.1:8080`.
Go changes trigger a rebuild, with template and CSS changes under `pkg/hio/ui` showing up on the next request.