// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package web connects the dashboard of package hio to dwoe: it implements the
// dashboard models over the read-only view of runs and runs the server.
package web

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/state"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/pkg/hio"
	"github.com/i-zaitsev/dwoe/pkg/hio/config"
	"github.com/i-zaitsev/dwoe/pkg/hio/data"
)

// Main runs the standalone dashboard and returns the process exit code.
func Main(args []string) int {
	cfg, err := config.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		config.Usage(os.Stderr)
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 2
	}
	env := config.NewEnv(cfg)

	provider.RegisterDefaultProviders()

	if err = Serve(context.Background(), env, Open(env.DataDir())); err != nil {
		env.AppLog().Error(err.Error())
		return 1
	}

	return 0
}

// NewModels returns the dashboard models over a read-only view of runs.
func NewModels(view *run.Viewer) data.Models {
	return data.Models{
		Workspaces: &workspaceModel{view: view},
		Batches:    &batchModel{view: view},
	}
}

// Open returns models that read the runs stored in datadir.
func Open(datadir string) data.Models {
	return NewModels(run.NewViewer(datadir, state.NewStore(datadir)))
}

// Serve runs the dashboard until the server fails or ctx is done.
func Serve(ctx context.Context, env *config.Env, models data.Models) error {
	app, err := hio.NewApp(env, models)
	if err != nil {
		return err
	}

	srv := hio.NewServer(env, app.Routes())
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()

	env.AppLog().Info("starting server", "addr", srv.Addr, "log_level", env.LogLevel())

	if err = srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}
