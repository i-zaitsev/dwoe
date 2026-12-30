package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
)

type exitError struct {
	code int
}

var errRunInterrupted = errors.New("interrupted")

func (e *exitError) Error() string {
	return fmt.Sprintf("workspace failed with exit code %d", e.code)
}

// runAttached prints the log of the run id until it closes, then reports the
// outcome and removes the sandbox. On interrupt, it stops the run and returns
// errRunInterrupted.
func runAttached(e *cli.Env, runner *run.Runner, id, name string) error {
	ctx := e.Context()
	logCtx, logCancel := context.WithCancel(ctx)
	defer logCancel()

	logs, err := runner.Logs(logCtx, id, true)
	if err != nil {
		slog.Error("run: cannot read running job logs", "err", err)
		errStop := runner.Stop(context.Background(), id, time.Minute)
		e.Error("failed to read the logs from the attached workspace")
		if errStop != nil {
			return fmt.Errorf("fatal: cannot stop the workspace: %w", errStop)
		}
		return err
	}

	type waited struct {
		code int
		err  error
	}
	done := make(chan waited, 1)
	go func() {
		code, errWait := runner.Wait(ctx, id)
		if errWait != nil {
			logCancel()
		}
		done <- waited{code: code, err: errWait}
	}()

	lines := make(chan string)
	go cli.ScanLogs(logCtx, logs, lines)

	for line := range lines {
		e.Print("%s\n", line)
	}

	res := <-done
	exitCode, waitErr := res.code, res.err

	if ctx.Err() != nil {
		e.Print("\nInterrupted. Stopping workspace %s...\n", name)
		bgCtx := context.Background()
		if errStop := runner.Stop(bgCtx, id, 30*time.Second); errStop != nil {
			slog.Error("run: stop on interrupt", "err", errStop)
		}
		if errCleanup := runner.Cleanup(bgCtx, id); errCleanup != nil {
			slog.Error("run: cleanup on interrupt", "err", errCleanup)
		}
		return errRunInterrupted
	}

	status := run.StatusCompleted
	if waitErr != nil || exitCode != 0 {
		status = run.StatusFailed
	}
	if errCleanup := runner.Cleanup(context.Background(), id); errCleanup != nil {
		slog.Error("run: cleanup", "err", errCleanup)
	}

	e.Print("Workspace %s: %s (exit code %d)\n", name, status, exitCode)
	if exitCode != 0 {
		return &exitError{code: exitCode}
	}
	return waitErr
}
