// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build integration

package cli_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/task/provider"
	"github.com/i-zaitsev/dwoe/internal/testutil"
)

func fatal(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(binaryPath, args...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("%v\nstdout: %s\nstderr: %s", err, outBuf.String(), errBuf.String())
	}
	return outBuf.String()
}

func writeTaskYAML(t *testing.T, dir, name, image, localPath string) string {
	t.Helper()
	return testutil.WriteTaskFile(t, filepath.Join(dir, "task.yaml"), &task.Config{
		Name:   name,
		Source: task.Source{LocalPath: localPath},
		Agent:  &task.Agent{Provider: provider.Provider{Model: "test"}, Image: image, MaxTurns: 1},
	})
}

func writeBatchTaskYAML(t *testing.T, dir, taskName, image, localPath string) string {
	t.Helper()
	return testutil.WriteBatchTaskFile(t, dir, &task.Config{
		Name:   taskName,
		Source: task.Source{LocalPath: localPath},
		Agent:  &task.Agent{Provider: provider.Provider{Model: "test"}, Image: image, MaxTurns: 1},
		Git:    &task.GitUser{Name: "Test", Email: "test@test.dev"},
	})
}

var idPattern = regexp.MustCompile(`- ID:\s+(\S+)`)

func parseID(t *testing.T, output string) string {
	t.Helper()
	m := idPattern.FindStringSubmatch(output)
	if len(m) < 2 {
		t.Fatalf("cannot parse ID from output:\n%s", output)
	}
	return m[1]
}

func destroyAll(t *testing.T, dataDir string) {
	t.Helper()
	cmd := exec.Command(binaryPath, "--datadir", dataDir, "destroy", "--all", "--force")
	_ = cmd.Run()
}

func cliArgs(dataDir string, args ...string) []string {
	return append([]string{"--datadir", dataDir, "--loglevel", "error"}, args...)
}

// runCLIFail runs the binary, expects it to fail, and returns its stderr.
func runCLIFail(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command(binaryPath, args...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err == nil {
		t.Fatalf("want an error\nstdout: %s\nstderr: %s", outBuf.String(), errBuf.String())
	}
	return errBuf.String()
}
