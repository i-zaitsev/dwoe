# Project Guidelines

These instructions apply to the whole repository.

## Project Overview

* `dwoe` is a Go CLI for running autonomous coding agents in isolated Docker containers 
* The main binary is built from `cmd/dwoe`
* The migration helper is built from `cmd/migrate`, which only exists to migrate old backups and deleted eventually
* The CLI starts and manages worker container
* It stores workspace data under the configured data directory
* It includes a web dashboard for monitoring workers, logs, batches, and diffs

## Repository Layout

### cmd

* CLI entry points
* Keep entry points like `cmd/dwoe/dwoe.go` and `cmd/web/web.go` 
* Thin and delegate behavior to packages

### internal 

- `internal`: application packages for CLI, agent, sandbox, Docker, run, workspace, state, task, logging, migrations, and utilities
- `internal/schema`: stream-json schema code and tests 
- Fixtures live in `schematest`


### pkg/hio

- The web dashboard, independent of `dwoe`: HTML pages with htmx, a JSON API under `/api/v1`, middleware, and SSE log streaming
- It must not import `internal`
- `pkg/hio/data`: the types and model interfaces the dashboard reads (no HTTP, no HTML)
- `pkg/hio/config`: server flags and the runtime environment (`Config`, `Env`)
- `pkg/hio/ui`: embedded templates (`layout/`, `pages/`, `partials/`) and static files
- htmx attributes belong in `layout/` and `partials/` only

### web

- Connects `pkg/hio` to `dwoe`.
- Implements the `data` models over the read-only run viewer and runs the server for `dwoe web` and `cmd/web`

### docker
- Dockerfiles for default agent and proxy images

### examples
* Example projects in `testdata` and the example tests that run them with the built `dwoe` binary
* The `out` folder is their ignored output

### test
* `test/integration`: integration tests, Docker-backed fixtures, and integration testdata.

## Development Commands

- `make build`: build `bin/dwoe` from `./cmd/dwoe`
- `make test`: run `go test ./...`
- `make test-v`: run verbose unit tests
- `make lint`: run formatting, vet, and `golangci-lint run` (with the Go toolchain declared in `go.mod`, so it works with a newer local Go)
- `make all`: run lint, tests, and build
- `make dev`: run the dashboard (`cmd/web`) with Air hot reload (`.air.toml`)
  - Templates and static files are read from `pkg/hio/ui` on every request
- `make integration-test`: run integration tests with `-tags=integration` (Docker is required!)

Before considering code complete, run the narrowest relevant tests first, then prefer `make test` and `make lint` when practical.

## Runtime Requirements

- Go 1.25.x
- Docker for normal `dwoe` operation and integration tests
- `golangci-lint` for `make lint`
- `air` for `make dev`

## Agent Commands

* Reusable agent command prompts can live under `agents/commands/`
* Keep these prompts agent-agnostic so different tools can read and reuse them to shape behavior
* This directory is ignored by Git because it is local workflow configuration, not project source

## Development Mode: Interactive & Incremental

When running in the `/iterator` mode, this is a guided, step-by-step development session.

1. One small step at a time: wait for approval before proceeding
2. Ask before creating: describe what you plan to write, get confirmation
3. Small files, small changes: prefer 20-50 lines per step
4. Longer runs allowed if enabled: when the user explicitly permits, proceed but stay within the current task scope only
5. Minimal code: only the necessary logic, no excessive defensive programming
6. No docstrings until requested: documentation is added as the final step after implementation is complete

## Workflow

1. Read the plan/TODO
2. Describe the first small piece to implement
3. Wait for approval until running in "don't ask" mode
4. Implement just that piece
5. Verify it compiles
6. Wait for the next instruction

## Conventions

- Follow standard Go conventions: https://go.dev/doc/effective_go
- Use `gofmt`/`goimports` formatting. Do not manually format
- Prefer the standard library
- Only introduce third-party packages when the standard library lacks the necessary functionality
- Use `go mod tidy` to keep `go.mod` clean after dependency changes
- Export only what needs to be exported. Keep the public API surface small
- Return errors rather than panicking
- Never discard errors with `_` unless there is a clear reason
- Wrap errors with `fmt.Errorf("context: %w", err)` to preserve the error chain
- Use guard clauses and early returns over deeply nested if/else
- Keep comments sparse and useful; avoid adding doc comments unless documentation is part of the task

## Restrictions

- DO NOT create entire packages in one go unless explicitly permitted
- DO NOT add extra guards, checks, or error handling beyond what is necessary
- DO NOT write docstrings or comments during implementation unless requested
- DO NOT expand the scope beyond the current task
- DO NOT rewrite unrelated code, generated assets, examples, or release artifacts
- Preserve existing user changes in the working tree

## Testing

- Add focused tests near the package being changed
- Use table-driven tests for functions with multiple input/output cases using `[]struct{...}` and `for _, tt := range tests { ... }`
- Use assertions from `github.com/i-zaitsev/pkg/assert`
- Use `t.Helper()` in test helper functions
- Use `t.TempDir()` for temp directories
- Use `TestMain` for global fixtures and only when strictly necessary
- Use `testdata/` directories for test fixtures
- Name test cases descriptively: `TestFunctionName_condition_expectedResult`
- Integration tests may require Docker images and should be run with `make integration-test`
- Keep the tests in four layers, and prefer the real thing over a stand-in:
  - unit tests of pure functions on values, with no files, subprocesses or sleeping
  - component tests on real files and real git in `t.TempDir()`; the only stand-in is the runtime (`sandbox.LocalRuntime` when a test must control timing)
  - example tests in `examples/` that run the built binary with the `noop` provider on the local runtime
  - Docker tests behind the `integration` tag, with the `noop` provider where no model is needed
- Do not inject functions into commands to avoid git or files in tests; use a temp repository
- The test mode of the binary is for tests only: `DWOE_TEST_CLOCK` (an RFC 3339 time) fixes the clock, `DWOE_TEST_SEED` makes IDs count up and names follow a seeded sequence

## Project Structure

- Follow the standard Go project layout: `cmd/`, `internal/`, `pkg/` where applicable
- Keep entry points like `cmd/dwoe/dwoe.go` thin: delegate to packages under `internal/`
- One package per directory. The package name matches the directory name

## Linting

* The project uses `.golangci.yml`
* The `depguard` enforces four rules:
  * `hio-independent-of-dwoe`: `pkg/hio` must not import `internal/` or `web/`
  * `hio-data-transport-free`: `pkg/hio/data` (non-test files) must not import `net/http`, `html/template`, or `text/template`
  * `docker-only-in-runtime`: only `internal/docker` and `test/integration` may import `github.com/moby/moby`; everything else uses `sandbox.Runtime`
  * `web-reads-only`: `web/` must not import `internal/docker` or `internal/sandbox`; it reads runs through `run.Viewer`
* `make lint` runs golangci-lint with the Go toolchain from `go.mod` (`LINT_TOOLCHAIN` in `Makefile`)

## Verification

Before considering work complete, run the relevant subset of:

```bash
go vet ./...
golangci-lint run ./...
go test ./...
```

For the standard project flow, these are also available through:

```bash
make test
make lint
make build
```

## Version Control

- Do not create commits unless the user asks
- If committing, sign with `git commit -S`: SSH signing is configured for this repository
- If requested to commit multiple changes or new files, organize them into separate chunks of related work
- If requested to make a specific commit like `git commit -S -m "feat: new feature"`, use the message verbatim, no extra content
- DO NOT add any self-references, agent attribution, or co-authored tags into commit messages
- DO NOT change a commit message or use bullet-point lists until requested
- All commits are authored by the currently configured git user
- If signing fails because the key is unavailable, prompt the user to add the signing key to the SSH agent
- Commit message example:
```
feat: export the log of a workspace as a file

* Add an output flag to the logs command
* Write the log to the given path instead of the terminal
* Refuse to overwrite an existing file
```
