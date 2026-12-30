# Default Agent Images

Example Dockerfiles for `dwoe` agents to work with Python, Go, C, and C++ codebases.

Every agent image is built from `dwoe-base`, which carries binaries for agent CLIs
(Claude Code and OpenAI Codex). Images are therefore provider-agnostic: the same image
runs either provider, selected by `agent.provider` in the task file. Language images only
add a toolchain on top.

Proxy image gives basic web isolation for workers running in containers. A proxy container is 
required unless `--noproxy` is used when a task is started.

## Images

| Tag                 | Dockerfile             | Contents                           |
|---------------------|------------------------|------------------------------------|
| `dwoe-base:latest`  | `Dockerfile.base`      | Debian Trixie, git, agent CLIs     |
| `dwoe-agent:c`      | `Dockerfile.c`         | Base plus gcc (C23), cmake, gdb    |
| `dwoe-agent:cpp`    | `Dockerfile.cpp`       | Base plus g++ (C++20), cmake, gdb  |
| `dwoe-agent:go`     | `Dockerfile.golang`    | Base plus the Go toolchain         |
| `dwoe-agent:python` | `Dockerfile.python`    | Base plus Python and uv            |
| `dwoe-agent:latest` | `Dockerfile.universal` | Base plus Go, Python/uv, C and C++ |
| `dwoe-proxy:latest` | `Dockerfile.proxy`     | Alpine and Squid                   |

The `dwoe-agent:latest` is the default when a task does not set `agent.image`. Prefer a
language image when a smaller container is enough: the universal image carries every
toolchain and is larger.

## Build

```bash
# Everything: base is built first, with others targets depending on base
make images

# One at a time
make image-base
make image-universal   # dwoe-agent:latest
make image-go
make image-python
make image-c
make image-cpp
make image-proxy       # required unless --noproxy is used
```

## Alternative Images 

There is no requirement to use provided images. Set `agent.image` option in YAML file to use any Docker image that 
runs an agentic loop. The only requirements are:

* The image must have an entrypoint that runs the agent. The agent command built by `dwoe` is passed as the container
  arguments; an entrypoint with its own loop can ignore it
* `/workspace` is mounted with a clone of the source code (read-write)
* `/logs` is mounted for log output (read-write)
* `/task` holds the prompt file and the spec file of the task (read-only)
* The guidelines of `dwoe` are mounted in the home folder of the agent, `/home/agent/.claude/CLAUDE.md` and
  `/home/agent/.codex/AGENTS.md` (read-only), and for Claude the settings file `/home/agent/.claude/settings.json`
* The entrypoint should write its output to `/logs/container.log` and its exit code to `/logs/exit_code`. Without
  them, the logs and the result show up only after `dwoe sync`

## Environment Variables

The following env vars are set by `dwoe` when starting a container:

| Variable                     | Usage                                               |
|------------------------------|-----------------------------------------------------|
| `WORKSPACE_ID`               | Sets a unique workspace identifier                  |
| `WORKSPACE_NAME`             | Sets a human-readable workspace name                |
| `AGENT_PROVIDER`             | Selected provider                                   |
| `AGENT_MODEL`                | Model to use (provider-agnostic)                    |
| `CLAUDE_MODEL`               | Model to use for Claude (same value as AGENT_MODEL) |
| `MAX_TURNS`                  | Maximum agent turns                                 |
| `GIT_USER_NAME`              | Git commit author name                              |
| `GIT_USER_EMAIL`             | Git commit author email                             |
| `TASK_PROMPT`                | Initial prompt for the agent (optional)             |
| `HTTP_PROXY` / `HTTPS_PROXY` | Proxy URL (when proxy is enabled)                   |
| `CLAUDE_CODE_OAUTH_TOKEN`    | OAuth token for Claude Code                         |
| `ANTHROPIC_API_KEY`          | API key for Claude Code                             |
| `CODEX_API_KEY`              | API key for the Codex CLI                           |
| `OPENAI_API_KEY`             | Fallback API key for the Codex CLI                  |

Provider credentials are passed through automatically from the host:
* The `anthropic` provider  forwards `CLAUDE_CODE_OAUTH_TOKEN` / `ANTHROPIC_API_KEY`, and 
* The `openai` provider forwards `CODEX_API_KEY` / `OPENAI_API_KEY`. 

Only these provider credentials and the task's `env_vars` are passed, when set.

## Entrypoint

The bundled `entrypoint.sh` sets up git and runs the agent command in a retry loop. The command is
built by `dwoe` for the selected provider and passed as the container arguments. The entrypoint writes
the output to `/logs/container.log` and the exit code to `/logs/exit_code`, which is where `dwoe` reads them.
The exit code is written after the log is complete.

A failed agent run is retried with a growing delay. After `DWOE_MAX_ATTEMPTS` runs (8 by default) the container
exits with the code of the last run. Set another limit with `env_vars` in the task file.

On `dwoe stop` the entrypoint ends the agent, or the wait between two runs, and exits with code 143.

Custom images can ignore this entrypoint entirely and define their own loop.

