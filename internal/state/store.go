// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package state provides file-based persistence for run records.
package state

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"github.com/i-zaitsev/dwoe/internal/run"
	"github.com/i-zaitsev/dwoe/internal/util"
)

// File is the on-disk JSON structure containing all run records.
type File struct {
	Version    int                    `json:"version"`
	Workspaces map[string]*run.Record `json:"workspaces"`
}

// schemaVersion is the version of the state file format that [Store] writes and
// requires.
const schemaVersion = 2

// Store manages a persistent run record in a JSON file.
// File locking protects all operations for concurrent access.
type Store struct {
	path string
}

// NewStore creates a new Store that persists state to {dataDir}/state.json.
func NewStore(dataDir string) *Store {
	return &Store{path: filepath.Join(dataDir, "state.json")}
}

// Save creates or updates a run record.
func (s *Store) Save(ws *run.Record) error {
	slog.Debug("state: save", "id", ws.ID)
	return s.withLock(func() error {
		f, err := s.readFile()
		if err != nil {
			return err
		}
		f.Workspaces[ws.ID] = ws
		return s.writeFile(f)
	})
}

// Load retrieves a run record by ID. Returns an error if not found.
func (s *Store) Load(id string) (*run.Record, error) {
	slog.Debug("state: load", "id", id)
	var result *run.Record
	err := s.withLock(func() error {
		f, err := s.readFile()
		if err != nil {
			return err
		}
		ws, ok := f.Workspaces[id]
		if !ok {
			return &run.NotFoundError{ID: id}
		}
		result = ws
		return nil
	})
	return result, err
}

// Update applies fn to the stored run record and saves the result in one
// locked step. Returns a NotFoundError if the run record does not exist.
func (s *Store) Update(id string, fn func(*run.Record) error) error {
	slog.Debug("state: update", "id", id)
	return s.withLock(func() error {
		f, err := s.readFile()
		if err != nil {
			return err
		}
		ws, ok := f.Workspaces[id]
		if !ok {
			return &run.NotFoundError{ID: id}
		}
		if errFn := fn(ws); errFn != nil {
			return errFn
		}
		return s.writeFile(f)
	})
}

// List returns all run records.
func (s *Store) List() ([]*run.Record, error) {
	slog.Debug("state: list")
	var result []*run.Record
	err := s.withLock(func() error {
		f, err := s.readFile()
		if err != nil {
			return err
		}
		for _, ws := range f.Workspaces {
			result = append(result, ws)
		}
		return nil
	})
	return result, err
}

// Delete removes a run record by ID.
// No error if not found.
func (s *Store) Delete(id string) error {
	slog.Debug("state: delete", "id", id)
	return s.withLock(func() error {
		f, err := s.readFile()
		if err != nil {
			return err
		}
		delete(f.Workspaces, id)
		return s.writeFile(f)
	})
}

// readFile returns the content of the state file, or an empty File if the file
// does not exist. It fails if the file uses an older schema version.
func (s *Store) readFile() (*File, error) {
	data, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return &File{Version: schemaVersion, Workspaces: map[string]*run.Record{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %s: %w", s.path, err)
	}
	var f File
	if errMarshal := json.Unmarshal(data, &f); errMarshal != nil {
		return nil, fmt.Errorf("failed to unmarshal file: %w", errMarshal)
	}
	if f.Version < schemaVersion {
		return nil, fmt.Errorf(
			"state.json uses schema v%d, expected v%d; run: dwoe-migrate %s",
			f.Version, schemaVersion, filepath.Dir(s.path))
	}
	if f.Workspaces == nil {
		f.Workspaces = map[string]*run.Record{}
	}
	return &f, nil
}

// empty is the line prefix of the indented state JSON.
const empty = ""

// twoSpaces is the indent of the state JSON.
const twoSpaces = "  "

// writeFile atomically replaces the state file with the JSON of f.
func (s *Store) writeFile(f *File) error {
	data, err := json.MarshalIndent(f, empty, twoSpaces)
	if err != nil {
		return fmt.Errorf("cannot marshal state: %w", err)
	}
	return util.WriteFileAtomic(s.path, data, 0o644)
}

// withLock runs fn while holding an exclusive lock on the lock file of the state file.
func (s *Store) withLock(fn func() error) error {
	f, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
	}()
	if errLock := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); errLock != nil {
		return errLock
	}
	defer func() {
		errUnlock := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		if errUnlock != nil {
			slog.Error("state: unlock", "path", s.path, "error", errUnlock)
		}
	}()
	return fn()
}
