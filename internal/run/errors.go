// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"errors"
	"strings"
)

var (
	// ErrWorkspaceDone reports a task that is already completed and unchanged.
	ErrWorkspaceDone = errors.New("workspace already done")

	// errContinueRequiresName reports a continue policy without a task name.
	errContinueRequiresName = errors.New("continue policy requires a task name")
)

// NotFoundError reports that no run matches an ID, a name or an ID prefix.
type NotFoundError struct {
	ID string
}

// Error returns a message like "abc123: not found".
func (e *NotFoundError) Error() string {
	if e.ID == "" {
		return "empty name or ID: not found"
	}
	return e.ID + ": not found"
}

// AmbiguousMatchError reports that an ID prefix matches more than one run.
type AmbiguousMatchError struct {
	Prefix string
	IDs    []string
}

// Error returns a message that lists the IDs matching the prefix.
func (e *AmbiguousMatchError) Error() string {
	return e.Prefix + ": ambiguous, matches " + strings.Join(e.IDs, ", ")
}
