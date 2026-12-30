// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sandbox

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Work is the code that a [TestRuntime] runs in place of a sandbox. It
// writes its output to out and returns its exit code.
type Work func(ctx context.Context, spec Spec, out io.Writer) int

// TestRuntime is a [Runtime] that runs its [Work] in this process, without
// isolation.
type TestRuntime struct {
	work  Work
	mu    sync.Mutex
	boxes map[string]*box
}

// box is one sandbox of a [TestRuntime].
type box struct {
	cancel context.CancelFunc
	done   chan struct{}
	code   int
}

// NewTestRuntime returns a runtime that runs work in this process, with no
// isolation.
func NewTestRuntime(work Work) *TestRuntime {
	return &TestRuntime{work: work, boxes: make(map[string]*box)}
}

// Name returns "test".
func (l *TestRuntime) Name() string { return "test" }

// Start runs the work of spec in the background. Its output goes to [LogFile]
// in spec.LogDir, and its exit code to [ExitFile] when it returns. It fails
// with [ErrExists] if a sandbox with the same name is still running, and
// replaces one that has finished.
func (l *TestRuntime) Start(ctx context.Context, spec Spec) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if b, ok := l.boxes[spec.Name]; ok && b.running() {
		return fmt.Errorf("%w: %s", ErrExists, spec.Name)
	}

	out, err := openLog(spec.LogDir)
	if err != nil {
		return fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}

	workCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	b := &box{cancel: cancel, done: make(chan struct{})}
	l.boxes[spec.Name] = b

	go func() {
		defer close(b.done)
		b.code = l.work(workCtx, spec, out)
		if errClose := closeLog(spec.LogDir, out, b.code); errClose != nil {
			slog.Warn("sandbox: close log", "name", spec.Name, "err", errClose)
		}
	}()

	return nil
}

// Stop cancels the work of the sandbox name and waits for it to return or for
// ctx to be done. The timeout is not used: cancelling is the only way to stop
// the work.
func (l *TestRuntime) Stop(ctx context.Context, name string, _ time.Duration) error {
	b, err := l.find(name)
	if err != nil {
		return err
	}
	b.cancel()
	select {
	case <-b.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Wait blocks until the work of the sandbox name returns, and returns its exit
// code.
func (l *TestRuntime) Wait(ctx context.Context, name string) (int, error) {
	b, err := l.find(name)
	if err != nil {
		return 0, err
	}
	select {
	case <-b.done:
		return b.code, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

// Status reports whether the sandbox name is running, and its exit code once
// it has finished. It returns [ErrNotFound] for an unknown name.
func (l *TestRuntime) Status(_ context.Context, name string) (Status, error) {
	b, err := l.find(name)
	if err != nil {
		return Status{}, err
	}
	if b.running() {
		return Status{Running: true}, nil
	}
	return Status{ExitCode: b.code}, nil
}

// running reports whether the work of the box has not returned yet.
func (b *box) running() bool {
	select {
	case <-b.done:
		return false
	default:
		return true
	}
}

// Remove cancels the work of the sandbox name, waits for it to return, and
// forgets the sandbox. Removing an unknown name is not an error.
func (l *TestRuntime) Remove(ctx context.Context, name string) error {
	l.mu.Lock()
	b, ok := l.boxes[name]
	delete(l.boxes, name)
	l.mu.Unlock()

	if !ok {
		return nil
	}
	b.cancel()
	select {
	case <-b.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// find returns the box of the sandbox name, or [ErrNotFound].
func (l *TestRuntime) find(name string) (*box, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	b, ok := l.boxes[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return b, nil
}

// openLog opens [LogFile] in logDir for appending. With an empty logDir the
// output is discarded.
func openLog(logDir string) (io.WriteCloser, error) {
	if logDir == "" {
		return nopCloser{io.Discard}, nil
	}
	return os.OpenFile(filepath.Join(logDir, LogFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// closeLog closes out and writes code to [ExitFile] in logDir. With an empty
// logDir nothing is written.
func closeLog(logDir string, out io.Closer, code int) error {
	if err := out.Close(); err != nil {
		return err
	}
	if logDir == "" {
		return nil
	}
	return os.WriteFile(filepath.Join(logDir, ExitFile), []byte(strconv.Itoa(code)+"\n"), 0o644)
}

// nopCloser is a writer whose Close does nothing.
type nopCloser struct {
	io.Writer
}

// Close does nothing.
func (nopCloser) Close() error { return nil }
