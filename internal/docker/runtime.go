// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// Runtime runs sandboxes as Docker containers and networks through a [Client].
type Runtime struct {
	cli *Client
}

// NewRuntime returns a sandbox runtime that runs sandboxes as Docker
// containers through cli.
func NewRuntime(cli *Client) *Runtime {
	return &Runtime{cli: cli}
}

// Name returns "docker".
func (r *Runtime) Name() string { return "docker" }

// Start creates and starts the containers and networks of spec. A finished
// sandbox with the same name is replaced, and a running one is a
// [sandbox.ErrExists]. Nothing is left behind on failure.
func (r *Runtime) Start(ctx context.Context, spec sandbox.Spec) error {
	p, err := newPlan(spec)
	if err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}

	st, err := r.Status(ctx, spec.Name)
	if err = startable(spec.Name, st, err); err != nil {
		return err
	}
	if err = r.Remove(ctx, spec.Name); err != nil {
		return err
	}

	if err = p.write(); err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}
	if err = start(ctx, p, namesOf(spec.Name), r.exec); err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}
	return nil
}

// Stop stops the containers of the sandbox name, giving the agent the timeout
// to exit.
func (r *Runtime) Stop(ctx context.Context, name string, timeout time.Duration) error {
	return stop(ctx, name, timeout, r.exec)
}

// Wait blocks until the agent of the sandbox name exits, and returns its exit
// code.
func (r *Runtime) Wait(ctx context.Context, name string) (int, error) {
	code, err := r.cli.WaitContainer(ctx, namesOf(name).Agent)
	if err != nil {
		return 0, wrap(name, err)
	}
	return code, nil
}

// Status reports whether the agent of the sandbox name is running, and its
// exit code once it has exited.
func (r *Runtime) Status(ctx context.Context, name string) (sandbox.Status, error) {
	info, err := r.cli.InspectContainer(ctx, namesOf(name).Agent)
	if err != nil {
		return sandbox.Status{}, wrap(name, err)
	}
	return statusOf(info), nil
}

// Remove removes the containers and networks of the sandbox name. If the
// sandbox did not write its own log, the container output is saved first.
// Removing a missing sandbox is not an error.
func (r *Runtime) Remove(ctx context.Context, name string) error {
	n := namesOf(name)
	if err := r.saveLog(ctx, n.Agent); err != nil {
		slog.Warn("sandbox: save log", "name", name, "err", err)
	}
	if err := removeAll(ctx, n, r.exec); err != nil {
		return fmt.Errorf("sandbox %s: %w", name, err)
	}
	return nil
}

// exec executes the operation o through the Docker client.
func (r *Runtime) exec(ctx context.Context, o op) error {
	switch o.Kind {
	case opNetwork:
		_, err := r.cli.CreateNetwork(ctx, o.Network)
		return err
	case opCreate:
		_, err := r.cli.CreateContainer(ctx, o.Container)
		return err
	case opStart:
		return r.cli.StartContainer(ctx, o.Name)
	case opStop:
		return r.cli.StopContainer(ctx, o.Name, o.Timeout)
	case opRemove:
		return r.cli.RemoveContainer(ctx, o.Name, true)
	case opRemoveNetwork:
		return r.cli.RemoveNetwork(ctx, o.Name)
	}
	return fmt.Errorf("unknown operation %d", o.Kind)
}

// saveLog saves the output of the agent container to the log file of the
// sandbox, unless the sandbox wrote that file itself.
func (r *Runtime) saveLog(ctx context.Context, agent string) error {
	info, err := r.cli.InspectContainer(ctx, agent)
	if cerrdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	logPath, ok := logDumpPath(info.Mounts, fileExists)
	if !ok {
		return nil
	}

	rc, err := r.cli.ContainerLogs(ctx, agent, false)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()

	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = io.Copy(f, rc); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// statusOf returns the sandbox status for the state of the agent container. An
// exited or dead container counts as finished, and so does one that was
// created and never started, which an interrupted start leaves behind.
func statusOf(info ContainerInfo) sandbox.Status {
	switch info.Status {
	case "exited", "dead", "created":
		return sandbox.Status{ExitCode: info.ExitCode}
	}
	return sandbox.Status{Running: true}
}

// startable returns an error if the sandbox name cannot be started, given the
// result of asking its status: [sandbox.ErrExists] while it runs, or the error
// of the status call unless it is a not-found.
func startable(name string, st sandbox.Status, err error) error {
	if err != nil && !errors.Is(err, sandbox.ErrNotFound) {
		return err
	}
	if st.Running {
		return fmt.Errorf("%w: %s", sandbox.ErrExists, name)
	}
	return nil
}

// logDumpPath returns the host path of the sandbox log and reports whether the
// container output should be saved there, which is when the log directory is
// mounted and the file does not exist.
func logDumpPath(mounts []Mount, exists func(path string) bool) (string, bool) {
	for _, m := range mounts {
		if m.Target != logTarget {
			continue
		}
		path := filepath.Join(m.Source, sandbox.LogFile)
		if exists(path) {
			return "", false
		}
		return path, true
	}
	return "", false
}

// fileExists reports whether anything exists at path, a link included.
func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// wrap returns err with the sandbox name, as a [sandbox.ErrNotFound] if the
// container or network does not exist.
func wrap(name string, err error) error {
	if cerrdefs.IsNotFound(err) {
		return fmt.Errorf("%w: %s", sandbox.ErrNotFound, name)
	}
	return fmt.Errorf("sandbox %s: %w", name, err)
}
