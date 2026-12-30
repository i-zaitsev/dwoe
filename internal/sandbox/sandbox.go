// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package sandbox describes an isolated execution in a runtime-neutral way, and
// the [Runtime] interface that a runtime implements. It has no knowledge of
// Docker.
package sandbox

import (
	"context"
	"errors"
	"time"
)

// LogFile and ExitFile are the names of the files that a sandbox writes to
// [Spec.LogDir]: its output and its exit code.
const (
	LogFile  = "container.log"
	ExitFile = "exit_code"
)

// ErrNotFound and ErrExists are returned by runtimes for a sandbox name that is
// unknown, and for a name that a running sandbox already uses.
var (
	ErrNotFound = errors.New("sandbox not found")
	ErrExists   = errors.New("sandbox already exists")
)

// Spec describes a sandbox to start: what runs in it, where its files live, its
// resource limits and its network policy.
type Spec struct {
	// Name is unique among the sandboxes of a runtime and is the handle for all
	// later calls.
	Name  string
	Image string
	// Command is the command to execute. An image entrypoint may wrap it.
	Command []string
	Env     map[string]string
	WorkDir string
	// LogDir is the host directory where the sandbox writes [LogFile] and
	// [ExitFile].
	LogDir string
	// Scratch is the host directory the runtime may use for its own files.
	Scratch string
	// Files are read-only files placed inside the sandbox.
	Files   []File
	CPUs    float64
	Memory  int64
	Network Network
}

// File is a file that a [Spec] places inside the sandbox.
type File struct {
	Path    string
	Content []byte
}

// Network is the network policy of a sandbox. With Open set, the sandbox is not
// restricted. Otherwise Allow lists the domains it may reach through its proxy.
type Network struct {
	Open       bool
	Allow      []string
	ProxyImage string
	ProxyPort  int
	Name       string
	Subnet     string
	Gateway    string
}

// Status is the state of a sandbox as its runtime reports it. ExitCode is only
// meaningful once Running is false.
type Status struct {
	Running  bool
	ExitCode int
}

// Runtime is the interface that a sandbox runtime implements. Each sandbox is
// addressed by the name in its [Spec]. Name returns the name of the runtime
// itself, which a run records.
type Runtime interface {
	Name() string
	Start(ctx context.Context, spec Spec) error
	Stop(ctx context.Context, name string, timeout time.Duration) error
	Wait(ctx context.Context, name string) (int, error)
	Status(ctx context.Context, name string) (Status, error)
	Remove(ctx context.Context, name string) error
}
