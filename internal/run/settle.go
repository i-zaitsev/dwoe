// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"errors"

	"github.com/i-zaitsev/dwoe/internal/run/rundir"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// action is what [Runner.Settle] does with a run.
type action int

// Actions that [decide] returns: leave the run alone, finish it, or mark it
// lost.
const (
	actNone action = iota
	actFinish
	actLose
)

// decide returns what to do with a run in the given status: finish it with an
// exit code, mark it lost, or leave it alone. The exit read from the run
// directory wins. The sandbox status is asked for only when the run is running
// and has no exit. An error from ask other than [sandbox.ErrNotFound] is
// returned, and the run is left alone.
func decide(status string, exit *rundir.Exit, ask func() (sandbox.Status, error)) (action, int, error) {
	if status != StatusRunning {
		return actNone, 0, nil
	}
	if exit != nil {
		return actFinish, exit.Code, nil
	}
	st, err := ask()
	switch {
	case errors.Is(err, sandbox.ErrNotFound):
		return actLose, 0, nil
	case err != nil:
		return actNone, 0, err
	case st.Running:
		return actNone, 0, nil
	}
	return actFinish, st.ExitCode, nil
}

// Observe returns rec as a reader should see it: a run that is recorded as
// running and has an exit is shown as finished. The stored record is not
// changed.
func Observe(rec Record, exit *rundir.Exit) Record {
	if exit != nil {
		rec.Finish(exit.Code, exit.At)
	}
	return rec
}
