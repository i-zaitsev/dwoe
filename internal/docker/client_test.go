// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build integration

package docker

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/i-zaitsev/pkg/assert"
)

var (
	testClient *Client
)

func TestMain(m *testing.M) {
	c, err := NewClient()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "docker unavailable: %v\n", err)
		os.Exit(0)
	}
	testClient = c
	defer func() {
		_ = testClient.Close()
		testClient = nil
	}()
	os.Exit(m.Run())
}

func TestClient_Ping(t *testing.T) {
	assert.ErrVal(t, testClient.Ping(context.Background())).Nil().Fatal()
}

func TestClient_BuildImage(t *testing.T) {
	dir := t.TempDir()
	dockerfile := filepath.Join(dir, "Dockerfile")
	assert.ErrVal(t, os.WriteFile(dockerfile, []byte("FROM alpine\n"), 0644)).Nil().Fatal()

	tag := "test-build-" + time.Now().Format("150405")
	assert.ErrVal(t, testClient.BuildImage(context.Background(), dockerfile, tag, io.Discard)).Nil().Fatal()
}

func TestClient_ContainerLifecycle(t *testing.T) {
	ctx := context.Background()
	name := "test-lifecycle-" + time.Now().Format("150405")

	id, err := testClient.CreateContainer(ctx, &ContainerConfig{Image: "alpine", Name: name})
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = testClient.RemoveContainer(ctx, id, true) })

	_, err = testClient.InspectContainer(ctx, id)
	assert.ErrVal(t, err).Nil().Fatal()

	assert.ErrVal(t, testClient.StartContainer(ctx, id)).Nil().Fatal()

	logs, err := testClient.ContainerLogs(ctx, id, false)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ErrVal(t, logs.Close()).Nil().Fatal()

	assert.ErrVal(t, testClient.StopContainer(ctx, id, 5*time.Second)).Nil().Fatal()

	_, err = testClient.WaitContainer(ctx, id)
	assert.ErrVal(t, err).Nil().Fatal()

	assert.ErrVal(t, testClient.RemoveContainer(ctx, id, true)).Nil().Fatal()
}

func TestClient_NetworkLifecycle(t *testing.T) {
	ctx := context.Background()
	name := "test-net-" + time.Now().Format("150405")
	cfg := &NetworkConfig{
		Name: name,
	}

	id, err := testClient.CreateNetwork(ctx, cfg)
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = testClient.RemoveNetwork(ctx, id) })
	if id == "" {
		t.Fatal("expected network ID")
	}

	gotID, err := testClient.GetNetworkID(ctx, name)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, gotID, id)

	assert.ErrVal(t, testClient.RemoveNetwork(ctx, id)).Nil().Fatal()
}

func TestClient_NetworkAlreadyExists(t *testing.T) {
	ctx := context.Background()
	name := "test-net-exists-" + time.Now().Format("150405")
	cfg := &NetworkConfig{
		Name: name,
	}

	id1, err := testClient.CreateNetwork(ctx, cfg)
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = testClient.RemoveNetwork(ctx, id1) })

	id2, err := testClient.CreateNetwork(ctx, cfg)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.Eq(t, id1, id2)
	assert.ErrVal(t, testClient.RemoveNetwork(ctx, id1)).Nil().Fatal()
}

func TestClient_NetworkAlreadyExists_notInternal_fails(t *testing.T) {
	ctx := context.Background()
	name := "test-net-open-" + time.Now().Format("150405")

	id, err := testClient.CreateNetwork(ctx, &NetworkConfig{Name: name})
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = testClient.RemoveNetwork(ctx, id) })

	_, err = testClient.CreateNetwork(ctx, &NetworkConfig{Name: name, Internal: true})
	assert.ErrVal(t, err).Contains("not internal").Fatal()
}

func TestClient_ContainerNetworkLifecycle(t *testing.T) {
	ctx := context.Background()
	ts := time.Now().Format("150405")
	netCfg := &NetworkConfig{
		Name:    "test-net-" + ts,
		Subnet:  "10.200.0.0/24",
		Gateway: "10.200.0.1",
	}
	containerCfg := &ContainerConfig{
		Image: "alpine",
		Name:  "test-cn-" + ts,
	}

	netID, err := testClient.CreateNetwork(ctx, netCfg)
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = testClient.RemoveNetwork(ctx, netID) })

	containerID, err := testClient.CreateContainer(ctx, containerCfg)
	assert.ErrVal(t, err).Nil().Fatal()
	t.Cleanup(func() { _ = testClient.RemoveContainer(ctx, containerID, true) })

	if netID == "" {
		t.Fatal("expected network ID")
	}
	if containerID == "" {
		t.Fatal("expected container ID")
	}

	assert.ErrVal(t, testClient.RemoveContainer(ctx, containerID, true)).Nil().Fatal()
	assert.ErrVal(t, testClient.RemoveNetwork(ctx, netID)).Nil().Fatal()
}
