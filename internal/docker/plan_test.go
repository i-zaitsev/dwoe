// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"testing"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/pkg/assert"
)

func testSpec(net sandbox.Network) sandbox.Spec {
	return sandbox.Spec{
		Name:    "job-0efff993",
		Image:   "dwoe-agent:go",
		Command: []string{"agent", "--do", "it"},
		Env:     map[string]string{"B": "2", "A": "1"},
		WorkDir: "/data/ws/workspace",
		LogDir:  "/data/ws/logs/agent",
		Scratch: "/data/ws",
		CPUs:    2,
		Memory:  4 << 30,
		Network: net,
	}
}

func filePaths(files []hostFile) []string {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	return paths
}

func fileContent(t *testing.T, files []hostFile, path string) string {
	t.Helper()
	for _, f := range files {
		if f.Path == path {
			return string(f.Content)
		}
	}
	t.Fatalf("no file %s in the plan", path)
	return ""
}

func TestNewPlan_openNetwork(t *testing.T) {
	t.Parallel()

	p, err := newPlan(testSpec(sandbox.Network{Open: true}))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, []NetworkConfig{{Name: "dwoe-job-0efff993-net"}}, p.Networks)
	assert.Nil(t, p.Proxy)
	assert.Len(t, p.Files, 0)
	assert.NoDiff(t, ContainerConfig{
		Image:   "dwoe-agent:go",
		Name:    "dwoe-job-0efff993-agent",
		Command: []string{"agent", "--do", "it"},
		Env:     []string{"A=1", "B=2"},
		Mounts: []Mount{
			{Source: "/data/ws/workspace", Target: "/workspace"},
			{Source: "/data/ws/logs/agent", Target: "/logs"},
		},
		NetworkID:  "dwoe-job-0efff993-net",
		Resources:  Resources{CPUs: 2, Memory: 4 << 30},
		WorkingDir: "/workspace",
	}, p.Agent)
}

func TestNewPlan_filteredNetwork(t *testing.T) {
	t.Parallel()

	p, err := newPlan(testSpec(sandbox.Network{
		Allow:      []string{"example.com", ".golang.org"},
		ProxyImage: "dwoe-proxy:latest",
		ProxyPort:  3128,
	}))

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, []NetworkConfig{
		{Name: "dwoe-job-0efff993-net", Internal: true},
		{Name: "dwoe-job-0efff993-egress"},
	}, p.Networks)
	assert.NoDiff(t, &ContainerConfig{
		Image: "dwoe-proxy:latest",
		Name:  "dwoe-job-0efff993-proxy",
		Mounts: []Mount{
			{Source: "/data/ws/proxy/squid.conf", Target: "/etc/squid/squid.conf", ReadOnly: true},
			{Source: "/data/ws/proxy/allowlist.txt", Target: "/etc/squid/allowlist.txt", ReadOnly: true},
			{Source: "/data/ws/logs/proxy", Target: "/var/log/squid"},
		},
		NetworkID:     "dwoe-job-0efff993-net",
		ExtraNetworks: []string{"dwoe-job-0efff993-egress"},
	}, p.Proxy)
	assert.Eq(t, p.Agent.NetworkID, "dwoe-job-0efff993-net")
	assert.Len(t, p.Agent.ExtraNetworks, 0)
	assert.Len(t, p.Proxy.Command, 0)
	assert.NoDiff(t, []string{
		"A=1",
		"B=2",
		"HTTPS_PROXY=http://dwoe-job-0efff993-proxy:3128",
		"HTTP_PROXY=http://dwoe-job-0efff993-proxy:3128",
	}, p.Agent.Env)
	assert.NoDiff(t, []string{"/data/ws/proxy", "/data/ws/logs/proxy"}, p.Dirs)
	assert.NoDiff(t, []string{"/data/ws/proxy/squid.conf", "/data/ws/proxy/allowlist.txt"}, filePaths(p.Files))
	assert.Contains(t, fileContent(t, p.Files, "/data/ws/proxy/squid.conf"), "http_port 3128")
	assert.ContainsAll(t, fileContent(t, p.Files, "/data/ws/proxy/allowlist.txt"), "example.com", ".golang.org")
}

func TestNewPlan_configuredNetwork(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		net  sandbox.Network
		want []NetworkConfig
	}{
		{
			name: "open",
			net:  sandbox.Network{Open: true, Name: "shared", Subnet: "10.1.0.0/24", Gateway: "10.1.0.1"},
			want: []NetworkConfig{{Name: "shared", Subnet: "10.1.0.0/24", Gateway: "10.1.0.1"}},
		},
		{
			name: "filtered",
			net:  sandbox.Network{Name: "shared", Subnet: "10.1.0.0/24", Gateway: "10.1.0.1", ProxyPort: 3128},
			want: []NetworkConfig{
				{Name: "shared", Subnet: "10.1.0.0/24", Gateway: "10.1.0.1", Internal: true},
				{Name: "dwoe-job-0efff993-egress"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p, err := newPlan(testSpec(tt.net))

			assert.ErrVal(t, err).Nil().Fatal()
			assert.NoDiff(t, tt.want, p.Networks)
			assert.Eq(t, p.Agent.NetworkID, "shared")
			if p.Proxy != nil {
				assert.Eq(t, p.Proxy.NetworkID, "shared")
				assert.Contains(t, p.Agent.Env[len(p.Agent.Env)-1], "http://dwoe-job-0efff993-proxy:3128")
			}
		})
	}
}

func TestNewPlan_files(t *testing.T) {
	t.Parallel()

	spec := testSpec(sandbox.Network{Open: true})
	spec.Files = []sandbox.File{
		{Path: "/home/agent/.claude/CLAUDE.md", Content: []byte("rules")},
		{Path: "/task/CLAUDE.md", Content: []byte("task")},
		{Path: "/task/config.yaml", Content: []byte("spec")},
	}

	p, err := newPlan(spec)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, []hostFile{
		{Path: "/data/ws/files/home/agent/.claude/CLAUDE.md", Content: []byte("rules")},
		{Path: "/data/ws/files/task/CLAUDE.md", Content: []byte("task")},
		{Path: "/data/ws/files/task/config.yaml", Content: []byte("spec")},
	}, p.Files)
	assert.NoDiff(t, Mount{
		Source:   "/data/ws/files/task/config.yaml",
		Target:   "/task/config.yaml",
		ReadOnly: true,
	}, p.Agent.Mounts[len(p.Agent.Mounts)-1])
}

func TestNames(t *testing.T) {
	t.Parallel()

	n := namesOf("job-0efff993")

	assert.NoDiff(t, names{
		Agent:  "dwoe-job-0efff993-agent",
		Proxy:  "dwoe-job-0efff993-proxy",
		Net:    "dwoe-job-0efff993-net",
		Egress: "dwoe-job-0efff993-egress",
	}, n)
}
