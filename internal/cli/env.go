// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// Env is a command execution environment.
//
// Each command should print its user-facing output and errors via Env and avoid
// printing directly to ensure that the commands are decoupled from I/O ops.
// Additionally, the Env provides the run viewer and runner, which might be
// different implementations depending on the context. (E.g., testing.)
//
// The use of ctx is up to the commands. The main function injects this value, which
// might enable interruptions and timeouts. By default, a simple [context.Background]
// is used.
type Env struct {
	mu        sync.Mutex
	stdout    io.Writer
	stderr    io.Writer
	ctx       context.Context
	dataDir   string
	sourceDir string
	model     string
	taskName  string
	noProxy   bool
	newViewer func() *run.Viewer
	newRunner func() (*run.Runner, error)
	// newRuntime, now, newID and newName replace the Docker runtime, the
	// system clock, random IDs and generated names when they are set.
	newRuntime func() (sandbox.Runtime, error)
	now        func() time.Time
	newID      func() string
	newName    func() string
	getenv     func(string) string
	provider   string
}

// NewEnv creates an Env that writes to the given stdout and stderr writers.
func NewEnv(wOut, wErr io.Writer) *Env {
	return &Env{
		stdout: wOut,
		stderr: wErr,
		ctx:    context.Background(),
		getenv: os.Getenv,
	}
}

// Stdout returns the standard output writer.
func (e *Env) Stdout() io.Writer {
	return e.stdout
}

// Stderr returns the standard error writer.
func (e *Env) Stderr() io.Writer {
	return e.stderr
}

// DataDir returns the configured data directory path.
func (e *Env) DataDir() string {
	return e.dataDir
}

// Viewer returns the read-only view of runs. It never talks to the runtime.
func (e *Env) Viewer() *run.Viewer {
	return e.newViewer()
}

// Runner returns the runner that creates, starts and closes runs.
func (e *Env) Runner() (*run.Runner, error) {
	return e.newRunner()
}

// Context returns the environment's context.
func (e *Env) Context() context.Context {
	return e.ctx
}

// Print writes formatted output to stdout.
func (e *Env) Print(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, _ = fmt.Fprintf(e.stdout, format, args...)
}

// Error writes formatted output to stderr.
func (e *Env) Error(format string, args ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, _ = fmt.Fprintf(e.stderr, format, args...)
}

// SetContext replaces the environment's context.
func (e *Env) SetContext(ctx context.Context) {
	e.ctx = ctx
}

// SetDataDir sets the data directory path.
func (e *Env) SetDataDir(dir string) {
	e.dataDir = dir
}

// SourceDir returns the global source directory override.
func (e *Env) SourceDir() string { return e.sourceDir }

// SetSourceDir sets the global source directory override.
func (e *Env) SetSourceDir(v string) { e.sourceDir = v }

// Model returns the global model override.
func (e *Env) Model() string { return e.model }

// SetModel sets the global model override.
func (e *Env) SetModel(v string) { e.model = v }

// NoProxy reports whether the proxy container is disabled.
func (e *Env) NoProxy() bool { return e.noProxy }

// SetNoProxy enables or disables the proxy container.
func (e *Env) SetNoProxy(v bool) { e.noProxy = v }

// TaskName returns the global task name override.
func (e *Env) TaskName() string { return e.taskName }

// SetTaskName sets the global task name override.
func (e *Env) SetTaskName(v string) { e.taskName = v }

// SetNewViewer replaces the factory function used to create a run viewer.
func (e *Env) SetNewViewer(fn func() *run.Viewer) {
	e.newViewer = fn
}

// SetNewRunner replaces the factory function used to create a runner.
func (e *Env) SetNewRunner(fn func() (*run.Runner, error)) {
	e.newRunner = fn
}

// SetGetenv replaces the function that reads environment variables.
func (e *Env) SetGetenv(getenv func(string) string) {
	e.getenv = getenv
}

// Provider returns the global provider for tasks that name none.
func (e *Env) Provider() string { return e.provider }

// SetProvider sets the global provider for tasks that name none.
func (e *Env) SetProvider(v string) { e.provider = v }

// SetNewRuntime replaces the Docker runtime of the runners that [Run] creates.
func (e *Env) SetNewRuntime(fn func() (sandbox.Runtime, error)) {
	e.newRuntime = fn
}

// SetClock replaces the system clock.
func (e *Env) SetClock(now func() time.Time) {
	e.now = now
}

// SetIDs replaces the source of the IDs of new runs and batches.
func (e *Env) SetIDs(newID func() string) {
	e.newID = newID
}

// SetNames replaces the source of the names of unnamed runs.
func (e *Env) SetNames(newName func() string) {
	e.newName = newName
}

// Now returns the current time of the env.
func (e *Env) Now() time.Time {
	if e.now != nil {
		return e.now()
	}
	return time.Now()
}

// NewID returns a new ID for a run or a batch.
func (e *Env) NewID() string {
	if e.newID != nil {
		return e.newID()
	}
	return uuid.New().String()
}

// runOptions returns the runner options for the sources that are set.
func (e *Env) runOptions() []run.Option {
	var opts []run.Option
	if e.now != nil {
		opts = append(opts, run.WithClock(e.now))
	}
	if e.newID != nil {
		opts = append(opts, run.WithIDs(e.newID))
	}
	if e.newName != nil {
		opts = append(opts, run.WithNames(e.newName))
	}
	return opts
}
