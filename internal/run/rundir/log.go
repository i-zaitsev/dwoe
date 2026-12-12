// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package rundir

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

const followPoll = 100 * time.Millisecond

// OpenLog opens the log written by the sandbox.
func (d Dir) OpenLog() (io.ReadCloser, error) {
	return os.Open(d.logFile())
}

// FollowLog returns a reader of the log that waits for new output. It ends
// once closed reports true and the rest of the log is read, and fails when ctx
// is done. The log file may not exist yet.
func (d Dir) FollowLog(ctx context.Context, closed func() bool) io.ReadCloser {
	return &follower{ctx: ctx, path: d.logFile(), closed: closed, quit: make(chan struct{})}
}

// logFile returns the path of the log file.
func (d Dir) logFile() string {
	return filepath.Join(d.Logs(), sandbox.LogFile)
}

// follower reads the log of a run as it grows. See [Dir.FollowLog].
type follower struct {
	ctx    context.Context
	path   string
	closed func() bool

	mu      sync.Mutex
	file    *os.File
	stopped bool
	quit    chan struct{}
}

// Read returns the next part of the log, waiting for it if there is none.
func (f *follower) Read(p []byte) (int, error) {
	for {
		done := f.closed()
		n, err := f.read(p)
		if n > 0 || err != nil {
			return n, err
		}
		if done {
			return 0, io.EOF
		}
		select {
		case <-f.quit:
			return 0, os.ErrClosed
		case <-f.ctx.Done():
			return 0, f.ctx.Err()
		case <-time.After(followPoll):
		}
	}
}

// read reads from the log file once, opening it if needed. It returns zero
// bytes and no error when there is nothing new or no file yet.
func (f *follower) read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.stopped {
		return 0, os.ErrClosed
	}
	if f.file == nil {
		file, err := os.Open(f.path)
		if err != nil {
			return 0, nil
		}
		f.file = file
	}
	n, err := f.file.Read(p)
	if err == io.EOF {
		err = nil
	}
	return n, err
}

// Close stops the follower and unblocks a waiting Read.
func (f *follower) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.stopped {
		return nil
	}
	f.stopped = true
	close(f.quit)
	if f.file == nil {
		return nil
	}
	return f.file.Close()
}
