// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i-zaitsev/pkg/assert"
)

func allowAll(Spec) error { return nil }

func hostSpec(t *testing.T, script string) Spec {
	t.Helper()
	return Spec{
		Name:    "job",
		Command: []string{"sh", "-c", script},
		Env:     map[string]string{"GREETING": "hello"},
		WorkDir: t.TempDir(),
		LogDir:  t.TempDir(),
	}
}

func TestHostRuntime_Start_runsToTheEnd(t *testing.T) {
	t.Parallel()

	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tests := []struct {
		name     string
		script   string
		wantCode int
		wantLog  string
		wantExit string
	}{
		{"success", `echo "$GREETING from $(basename "$PWD")"; echo warn >&2`, 0, "hello from 001\nwarn\n", "0\n"},
		{"failure", `echo broken; exit 3`, 3, "broken\n", "3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			rt := NewHostRuntime(allowAll, func() time.Time { return at })
			spec := hostSpec(t, tt.script)

			assert.ErrVal(t, rt.Start(ctx, spec)).Nil().Fatal()

			log, err := os.ReadFile(filepath.Join(spec.LogDir, LogFile))
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, string(log), tt.wantLog)
			exit, err := os.ReadFile(filepath.Join(spec.LogDir, ExitFile))
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, string(exit), tt.wantExit)
			info, err := os.Stat(filepath.Join(spec.LogDir, ExitFile))
			assert.ErrVal(t, err).Nil().Fatal()
			assert.True(t, info.ModTime().Equal(at))

			st, err := rt.Status(ctx, spec.Name)
			assert.ErrVal(t, err).Nil().Fatal()
			assert.NoDiff(t, Status{ExitCode: tt.wantCode}, st)
			code, err := rt.Wait(ctx, spec.Name)
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, code, tt.wantCode)
			assert.ErrVal(t, rt.Stop(ctx, spec.Name, time.Second)).Nil().Fatal()

			assert.ErrVal(t, rt.Remove(ctx, spec.Name)).Nil().Fatal()
			_, err = rt.Status(ctx, spec.Name)
			assert.ErrVal(t, err).Is(ErrNotFound).Fatal()
		})
	}
}

func TestHostRuntime_Start_refusals(t *testing.T) {
	t.Parallel()

	errNo := errors.New("not allowed")
	tests := []struct {
		name    string
		allow   func(Spec) error
		command []string
		wantErr string
	}{
		{"not_allowed", func(Spec) error { return errNo }, []string{"sh", "-c", "touch ran"}, "not allowed"},
		{"no_command", allowAll, nil, "no command"},
		{"missing_program", allowAll, []string{"no-such-program-dwoe"}, "no-such-program-dwoe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt := NewHostRuntime(tt.allow, time.Now)
			spec := hostSpec(t, "")
			spec.Command = tt.command

			err := rt.Start(context.Background(), spec)

			assert.ErrVal(t, err).Contains(tt.wantErr).Fatal()
			assert.NoPathExists(t, filepath.Join(spec.WorkDir, "ran"))
			assert.NoPathExists(t, filepath.Join(spec.LogDir, ExitFile))
			_, err = rt.Status(context.Background(), spec.Name)
			assert.ErrVal(t, err).Is(ErrNotFound).Fatal()
		})
	}
}

func TestHostRuntime_unknownName_isNotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt := NewHostRuntime(allowAll, time.Now)

	_, err := rt.Wait(ctx, "ghost")
	assert.ErrVal(t, err).Is(ErrNotFound).Fatal()
	assert.ErrVal(t, rt.Stop(ctx, "ghost", time.Second)).Is(ErrNotFound).Fatal()
	assert.ErrVal(t, rt.Remove(ctx, "ghost")).Nil().Fatal()
}
