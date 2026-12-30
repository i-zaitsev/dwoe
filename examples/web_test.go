// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package examples_test

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestWeb_servesTheDataOfARun runs the dashboard of the binary on the data of
// a finished and a pending run, and checks every page and API route: status,
// a complete document, no writes to the state, and a clean stop.
func TestWeb_servesTheDataOfARun(t *testing.T) {
	x := newExampleIn("05-collect-patches", "web")
	for _, args := range [][]string{{"run", "-d", "task.yaml"}, {"sync"}, {"create", "--name", "waiting", "task.yaml"}} {
		if out, err := x.command(args...).CombinedOutput(); err != nil {
			t.Fatalf("dwoe %v: %v\n%s", args, err, out)
		}
	}
	const done, pending = "00000001-0000-4000-8000-000000000000", "00000002-0000-4000-8000-000000000000"
	stateBefore := readFile(t, filepath.Join(x.data, "state.json"))

	port := freePort(t)
	server := x.command("web", "--port", fmt.Sprint(port))
	server.Stdout, server.Stderr = io.Discard, os.Stderr
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			_ = server.Process.Kill()
		}
	})
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitUp(t, base+"/api/v1/healthcheck")

	tests := []struct {
		path     string
		code     int
		contains string
	}{
		{"/", 200, "slugify"},
		{"/batches", 200, "</html>"},
		{"/api/v1/healthcheck", 200, ""},
		{"/api/v1/workspaces", 200, done},
		{"/api/v1/batches", 200, ""},
		{"/workspaces/" + done, 200, "</html>"},
		{"/workspaces/" + done + "/info", 200, "completed"},
		{"/workspaces/" + done + "/diff", 200, "NOOP.md"},
		{"/workspaces/" + done + "/logs", 200, "noop agent"},
		{"/workspaces/" + done + "/logs/stream", 200, ""},
		{"/api/v1/workspaces/" + done, 200, "slugify"},
		{"/api/v1/workspaces/" + done + "/diff", 200, "NOOP.md"},
		{"/api/v1/workspaces/" + done + "/logs", 200, "noop agent"},
		{"/api/v1/workspaces/" + done + "/logs/stream", 200, "noop agent"},
		{"/workspaces/" + pending, 200, "waiting"},
		{"/workspaces/" + pending + "/info", 200, "pending"},
		{"/workspaces/" + pending + "/logs", 404, "Not available"},
		{"/api/v1/workspaces/" + pending + "/logs", 404, ""},
		{"/workspaces/no-such-id", 404, ""},
		{"/api/v1/workspaces/no-such-id", 404, ""},
		{"/no-such-page", 404, ""},
	}
	client := &http.Client{Timeout: 20 * time.Second}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp, err := client.Get(base + tt.path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tt.code {
				t.Errorf("status %d, want %d\n%s", resp.StatusCode, tt.code, body)
			}
			if !strings.Contains(string(body), tt.contains) {
				t.Errorf("body does not contain %q:\n%s", tt.contains, body)
			}
			for _, bad := range []string{"Internal Server Error", "template:", "runtime error"} {
				if strings.Contains(string(body), bad) {
					t.Errorf("body contains %q:\n%s", bad, body)
				}
			}
		})
	}

	if after := readFile(t, filepath.Join(x.data, "state.json")); after != stateBefore {
		t.Errorf("the dashboard changed the state file")
	}

	if err := server.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	go func() { exited <- server.Wait() }()
	select {
	case <-exited:
		stopped = true
	case <-time.After(15 * time.Second):
		t.Error("the dashboard did not stop on SIGTERM")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func waitUp(t *testing.T, url string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return
		}
	}
	t.Fatalf("the dashboard did not come up at %s", url)
}
