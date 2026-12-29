// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/state"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/testutil"
	"github.com/i-zaitsev/pkg/assert"
)

type faultyRuntime struct {
	sandbox.Runtime
	name      string
	startErr  error
	statusErr error
	stopErr   error
	removeErr error
	// afterStatus and afterStop run once the wrapped call has returned, in
	// place of another process that acts in that moment.
	afterStatus func()
	afterStop   func()
}

func (b *faultyRuntime) Name() string {
	if b.name != "" {
		return b.name
	}
	return b.Runtime.Name()
}

func (b *faultyRuntime) Start(ctx context.Context, spec sandbox.Spec) error {
	if b.startErr != nil {
		return b.startErr
	}
	return b.Runtime.Start(ctx, spec)
}

func (b *faultyRuntime) Status(ctx context.Context, name string) (sandbox.Status, error) {
	if b.statusErr != nil {
		return sandbox.Status{}, b.statusErr
	}
	st, err := b.Runtime.Status(ctx, name)
	if hook := b.afterStatus; hook != nil {
		b.afterStatus = nil
		hook()
	}
	return st, err
}

func (b *faultyRuntime) Stop(ctx context.Context, name string, timeout time.Duration) error {
	if b.stopErr != nil {
		return b.stopErr
	}
	err := b.Runtime.Stop(ctx, name, timeout)
	if hook := b.afterStop; hook != nil {
		b.afterStop = nil
		hook()
	}
	return err
}

func (b *faultyRuntime) Remove(ctx context.Context, name string) error {
	if b.removeErr != nil {
		return b.removeErr
	}
	return b.Runtime.Remove(ctx, name)
}

type fixture struct {
	dataDir string
	store   *state.Store
	rt      *faultyRuntime
	viewer  *run.Viewer
	runner  *run.Runner
	release chan int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		dataDir: t.TempDir(),
		release: make(chan int),
	}
	f.store = state.NewStore(f.dataDir)
	f.rt = &faultyRuntime{Runtime: sandbox.NewTestRuntime(f.work)}
	f.viewer = run.NewViewer(f.dataDir, f.store)
	f.runner = run.NewRunner(f.dataDir, f.store, f.rt)
	return f
}

func (f *fixture) work(ctx context.Context, spec sandbox.Spec, out io.Writer) int {
	_, _ = fmt.Fprintln(out, "started "+spec.Name)
	select {
	case code := <-f.release:
		return code
	case <-ctx.Done():
		return 137
	}
}

func (f *fixture) exit(t *testing.T, r *run.Run, code int) {
	t.Helper()
	select {
	case f.release <- code:
	case <-time.After(5 * time.Second):
		t.Fatal("no running work to release")
	}
	_, err := f.rt.Wait(context.Background(), f.stored(t, r.ID).Sandbox)
	assert.ErrVal(t, err).Nil().Fatal()
}

func (f *fixture) boxStatus(t *testing.T, name string) (sandbox.Status, error) {
	t.Helper()
	return f.rt.Runtime.Status(context.Background(), name)
}

type seedOpt func(rec *run.Record)

func named(name string) seedOpt {
	return func(rec *run.Record) { rec.Name = name }
}

func createdAt(at time.Time) seedOpt {
	return func(rec *run.Record) { rec.CreatedAt = &at }
}

func (f *fixture) seed(t *testing.T, id, status string, opts ...seedOpt) *run.Record {
	t.Helper()
	rec := &run.Record{ID: id, Name: id + "-name", Status: status}
	for _, opt := range opts {
		opt(rec)
	}
	rec.BasePath = testutil.RunDir(t, f.dataDir, id, rec.Name)
	assert.ErrVal(t, f.store.Save(rec)).Nil().Fatal()
	return rec
}

func (f *fixture) stored(t *testing.T, id string) *run.Record {
	t.Helper()
	rec, err := f.store.Load(id)
	assert.ErrVal(t, err).Nil().Fatal()
	return rec
}

func (f *fixture) started(t *testing.T, name string) *run.Run {
	t.Helper()
	r, err := f.runner.Create(testTask(&task.Config{
		Name:   name,
		Source: task.Source{LocalPath: testutil.GitRepo(t, nil)},
	}))
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, f.runner.Start(context.Background(), r.ID)).Nil().Fatal()
	box := f.stored(t, r.ID).Sandbox
	t.Cleanup(func() { _ = f.rt.Runtime.Remove(context.Background(), box) })
	return r
}

func testTask(cfg *task.Config) *task.Config {
	return task.NewFrom(cfg, task.NewGlobal())
}

func writeExit(t *testing.T, rec *run.Record, code int) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(rec.Dir().Logs(), sandbox.ExitFile), fmt.Sprintf("%d\n", code))
}

func writeLog(t *testing.T, rec *run.Record, content string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(rec.Dir().Logs(), sandbox.LogFile), content)
}

func mustGit(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, dir, file, content, msg string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(dir, file), content)
	mustGit(t, "-C", dir, "add", ".")
	mustGit(t, "-C", dir,
		"-c", "user.name=Agent", "-c", "user.email=agent@test.dev", "-c", "commit.gpgsign=false",
		"commit", "-m", msg)
}

func readAll(t *testing.T, rc io.ReadCloser) string {
	t.Helper()
	data, err := io.ReadAll(rc)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, rc.Close()).Nil().Fatal()
	return string(data)
}

func stateFile(t *testing.T, f *fixture) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dataDir, "state.json"))
	assert.ErrVal(t, err).Nil().Fatal()
	return string(data)
}
