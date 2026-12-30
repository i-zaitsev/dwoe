// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package batchinfo provides functions for collecting results of a batch work.
// The Result data type holds information about a single collected entry.
// The package does not manage tasks but only collects the information and does reporting.
package batchinfo

import (
	"fmt"
	"strings"

	"github.com/i-zaitsev/dwoe/internal/batch"
	"github.com/i-zaitsev/dwoe/internal/cli"
	"github.com/i-zaitsev/dwoe/internal/run"
)

// Result holds the outcome of processing a single batch entry.
type Result struct {
	Run        string // name of the run, empty without a workspace
	TaskFile   string // task file of the entry
	N          int    // the number of commits or patches written
	Err        error  // error if the entry failed
	NotStarted bool   // true when the entry has no workspace
}

// Collect resolves the runs of all batch entries through the viewer, one
// after another, and calls work for each run that was found.
func Collect(e *cli.Env, rec *batch.Record, work func(*run.Run) (int, error)) []Result {
	viewer := e.Viewer()
	results := make([]Result, 0, len(rec.Entries))
	for _, entry := range rec.Entries {
		res := Result{TaskFile: entry.TaskFile}
		if entry.WorkspaceID == "" {
			res.NotStarted = true
			results = append(results, res)
			continue
		}
		ws, err := viewer.Resolve(entry.WorkspaceID)
		if err != nil {
			res.Err = err
			results = append(results, res)
			continue
		}
		res.Run = ws.Name
		res.N, res.Err = work(ws)
		results = append(results, res)
	}
	return results
}

// Report prints one line per result and returns the number of results with
// a nonzero N and the number of failed ones. The unit is the label of N,
// e.g. "patch(es)"; a result with zero N is printed as none, e.g. "no commits".
func Report(e *cli.Env, results []Result, unit, none string) (written, failed int) {
	nameWidth, taskWidth := 0, 0
	for _, res := range results {
		nameWidth = max(nameWidth, len(runName(res)))
		taskWidth = max(taskWidth, len(taskFile(res)))
	}
	for _, res := range results {
		var outcome string
		switch {
		case res.NotStarted:
			outcome = "not started"
			failed++
		case res.Err != nil:
			first, _, _ := strings.Cut(res.Err.Error(), "\n")
			outcome = "failed: " + first
			failed++
		case res.N == 0:
			outcome = none
		default:
			outcome = fmt.Sprintf("%d %s", res.N, unit)
			written++
		}
		e.Print(" %-*s  %-*s %s\n", nameWidth, runName(res), taskWidth, taskFile(res), outcome)
	}
	return written, failed
}

// runName returns the run name of res for a report line.
func runName(res Result) string {
	if res.Run == "" {
		return "(no workspace)"
	}
	return res.Run
}

// taskFile returns the task file of res for a report line.
func taskFile(res Result) string {
	if res.TaskFile == "" {
		return "-"
	}
	return res.TaskFile
}
