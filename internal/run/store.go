// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

// Reader loads the records of runs without changing them.
type Reader interface {
	Load(id string) (*Record, error)
	List() ([]*Record, error)
}

// Store is a [Reader] that also saves, updates and deletes the records of runs.
type Store interface {
	Reader
	Save(rec *Record) error
	Update(id string, fn func(*Record) error) error
	Delete(id string) error
}
