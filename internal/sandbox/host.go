// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// HostRuntime is a [Runtime] that runs the command of a sandbox on the host,
// in its work directory, without any isolation. Start returns when the
// command has ended, with its output in [LogFile] and its exit code in
// [ExitFile], so a later process learns the outcome from these files.
type HostRuntime struct {
	allow func(Spec) error
	now   func() time.Time

	mu    sync.Mutex
	codes map[string]int
}

// NewHostRuntime returns a runtime that runs a spec on the host if allow
// accepts it. The exit file gets the time of now.
func NewHostRuntime(allow func(Spec) error, now func() time.Time) *HostRuntime {
	return &HostRuntime{allow: allow, now: now, codes: make(map[string]int)}
}

// Start runs the command of spec to its end. A command that fails is not an
// error: its exit code is recorded. Start fails if the spec is not allowed or
// the command cannot be run at all.
func (h *HostRuntime) Start(ctx context.Context, spec Spec) error {
	if err := h.allow(spec); err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}
	if len(spec.Command) == 0 {
		return fmt.Errorf("sandbox %s: no command", spec.Name)
	}
	out, err := openLog(spec.LogDir)
	if err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}

	cmd := exec.CommandContext(ctx, spec.Command[0], spec.Command[1:]...)
	cmd.Dir = spec.WorkDir
	cmd.Env = os.Environ()
	for key, val := range spec.Env {
		cmd.Env = append(cmd.Env, key+"="+val)
	}
	cmd.Stdout = out
	cmd.Stderr = out

	code := 0
	errRun := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(errRun, &exit):
		code = exit.ExitCode()
	case errRun != nil:
		_ = out.Close()
		return fmt.Errorf("sandbox %s: %w", spec.Name, errRun)
	}
	if err = closeLog(spec.LogDir, out, code); err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}
	if spec.LogDir != "" {
		at := h.now()
		if err = os.Chtimes(filepath.Join(spec.LogDir, ExitFile), at, at); err != nil {
			return fmt.Errorf("sandbox %s: %w", spec.Name, err)
		}
	}

	h.mu.Lock()
	h.codes[spec.Name] = code
	h.mu.Unlock()
	return nil
}

// Stop does nothing for a sandbox that this process ran, because it has
// already ended. It returns [ErrNotFound] for any other name.
func (h *HostRuntime) Stop(_ context.Context, name string, _ time.Duration) error {
	_, err := h.code(name)
	return err
}

// Wait returns the exit code of a sandbox that this process ran, and
// [ErrNotFound] for any other name.
func (h *HostRuntime) Wait(_ context.Context, name string) (int, error) {
	return h.code(name)
}

// Status reports a sandbox that this process ran as finished with its exit
// code. It returns [ErrNotFound] for any other name.
func (h *HostRuntime) Status(_ context.Context, name string) (Status, error) {
	code, err := h.code(name)
	if err != nil {
		return Status{}, err
	}
	return Status{ExitCode: code}, nil
}

// Remove forgets the sandbox name. There is nothing else to remove.
func (h *HostRuntime) Remove(_ context.Context, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.codes, name)
	return nil
}

// code returns the exit code of the sandbox name, or [ErrNotFound].
func (h *HostRuntime) code(name string) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	code, ok := h.codes[name]
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return code, nil
}
