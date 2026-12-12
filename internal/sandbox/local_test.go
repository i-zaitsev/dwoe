// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sandbox

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i-zaitsev/pkg/assert"
)

func exitWith(code int, lines ...string) Work {
	return func(_ context.Context, _ Spec, out io.Writer) int {
		for _, line := range lines {
			_, _ = fmt.Fprintln(out, line)
		}
		return code
	}
}

func untilCancelled(ctx context.Context, _ Spec, _ io.Writer) int {
	<-ctx.Done()
	return 137
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	assert.ErrVal(t, err).Nil().Fatal()
	return string(data)
}

func TestLocalRuntime_Wait_returnsExitCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		code int
	}{
		{"success", 0},
		{"failure", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			box := NewLocalRuntime(exitWith(tt.code))

			assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Nil().Fatal()
			code, err := box.Wait(ctx, "a")

			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, code, tt.code)
		})
	}
}

func TestLocalRuntime_Start_writesLogAndExitCode(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	logDir := t.TempDir()
	box := NewLocalRuntime(exitWith(2, "one", "two"))

	assert.ErrVal(t, box.Start(ctx, Spec{Name: "a", LogDir: logDir})).Nil().Fatal()
	_, err := box.Wait(ctx, "a")
	assert.ErrVal(t, err).Nil().Fatal()

	assert.Eq(t, readFile(t, filepath.Join(logDir, LogFile)), "one\ntwo\n")
	assert.Eq(t, readFile(t, filepath.Join(logDir, ExitFile)), "2\n")
}

func TestLocalRuntime_Start_passesSpecToWork(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	got := make(chan Spec, 1)
	box := NewLocalRuntime(func(_ context.Context, spec Spec, _ io.Writer) int {
		got <- spec
		return 0
	})

	spec := Spec{Name: "a", Image: "img", Env: map[string]string{"K": "V"}}
	assert.ErrVal(t, box.Start(ctx, spec)).Nil().Fatal()

	assert.NoDiff(t, spec, <-got)
}

func TestLocalRuntime_Start_runningName_fails(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	box := NewLocalRuntime(untilCancelled)

	assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Nil().Fatal()
	assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Is(ErrExists).Fatal()

	assert.ErrVal(t, box.Stop(ctx, "a", time.Second)).Nil().Fatal()
}

func TestLocalRuntime_Start_finishedName_isReplaced(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	codes := make(chan int, 2)
	codes <- 1
	codes <- 2
	box := NewLocalRuntime(func(context.Context, Spec, io.Writer) int { return <-codes })

	for _, want := range []int{1, 2} {
		assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Nil().Fatal()
		code, err := box.Wait(ctx, "a")
		assert.ErrVal(t, err).Nil().Fatal()
		assert.Eq(t, code, want)
	}
}

func TestLocalRuntime_Status(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	box := NewLocalRuntime(untilCancelled)

	_, err := box.Status(ctx, "a")
	assert.ErrVal(t, err).Is(ErrNotFound).Fatal()

	assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Nil().Fatal()
	st, err := box.Status(ctx, "a")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, Status{Running: true}, st)

	assert.ErrVal(t, box.Stop(ctx, "a", time.Second)).Nil().Fatal()
	st, err = box.Status(ctx, "a")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, Status{ExitCode: 137}, st)

	assert.ErrVal(t, box.Remove(ctx, "a")).Nil().Fatal()
	_, err = box.Status(ctx, "a")
	assert.ErrVal(t, err).Is(ErrNotFound).Fatal()
}

func TestLocalRuntime_Stop_cancelsWork(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	box := NewLocalRuntime(untilCancelled)

	assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Nil().Fatal()
	assert.ErrVal(t, box.Stop(ctx, "a", time.Second)).Nil().Fatal()

	code, err := box.Wait(ctx, "a")
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, code, 137)
}

func TestLocalRuntime_Wait_contextDone_returnsError(t *testing.T) {
	t.Parallel()

	box := NewLocalRuntime(untilCancelled)
	assert.ErrVal(t, box.Start(context.Background(), Spec{Name: "a"})).Nil().Fatal()
	t.Cleanup(func() { _ = box.Remove(context.Background(), "a") })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := box.Wait(ctx, "a")
	assert.ErrVal(t, err).Is(context.Canceled).Fatal()
}

func TestLocalRuntime_Remove_stopsAndForgets(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	stopped := make(chan struct{})
	box := NewLocalRuntime(func(ctx context.Context, _ Spec, _ io.Writer) int {
		<-ctx.Done()
		close(stopped)
		return 0
	})

	assert.ErrVal(t, box.Start(ctx, Spec{Name: "a"})).Nil().Fatal()
	assert.ErrVal(t, box.Remove(ctx, "a")).Nil().Fatal()
	select {
	case <-stopped:
	default:
		t.Fatal("Remove returned before the work stopped")
	}

	assert.ErrVal(t, box.Remove(ctx, "a")).Nil().Fatal()
	assert.ErrVal(t, box.Stop(ctx, "a", time.Second)).Is(ErrNotFound).Fatal()
	_, err := box.Wait(ctx, "a")
	assert.ErrVal(t, err).Is(ErrNotFound).Fatal()
}
