// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cli

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/i-zaitsev/dwoe/internal/namegen"
)

// Test-only environment variables. They make the output of dwoe the same on
// every run: envTestClock fixes the time, envTestSeed makes IDs count up and
// names follow a seeded sequence.
const (
	envTestClock = "DWOE_TEST_CLOCK"
	envTestSeed  = "DWOE_TEST_SEED"

	// testIDsFile holds the last ID number given out in a data directory.
	testIDsFile = "test-ids"
)

// useTestSources applies the test-only environment variables to the sources
// of time, IDs and names that are not set yet.
func (e *Env) useTestSources(dataDir string) error {
	if clock := e.getenv(envTestClock); clock != "" && e.now == nil {
		at, err := time.Parse(time.RFC3339, clock)
		if err != nil {
			return fmt.Errorf("%s: %w", envTestClock, err)
		}
		e.now = func() time.Time { return at }
	}
	if seed := e.getenv(envTestSeed); seed != "" {
		n, err := strconv.ParseUint(seed, 10, 64)
		if err != nil {
			return fmt.Errorf("%s: %w", envTestSeed, err)
		}
		if e.newID == nil {
			e.newID = func() string { return countingID(dataDir) }
		}
		if e.newName == nil {
			e.newName = namegen.NewGenerator(n)
		}
	}
	return nil
}

// countingID returns the next ID of the data directory: the number in
// [testIDsFile] plus one, in the shape of a UUID. The number comes first, so
// short IDs differ.
func countingID(dataDir string) string {
	path := filepath.Join(dataDir, testIDsFile)
	last := 0
	if data, err := os.ReadFile(path); err == nil {
		last, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	next := last + 1
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		slog.Error("cli: test ids", "err", err)
	}
	if err := os.WriteFile(path, []byte(strconv.Itoa(next)+"\n"), 0o644); err != nil {
		slog.Error("cli: test ids", "err", err)
	}
	return fmt.Sprintf("%08d-0000-4000-8000-000000000000", next)
}
