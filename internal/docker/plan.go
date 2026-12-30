// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/template"
)

// workTarget and logTarget are the paths of the workspace and the logs in the
// agent container.
const (
	workTarget = "/workspace"
	logTarget  = "/logs"
)

// hostFile describes a file that [plan.write] creates on the host.
type hostFile struct {
	Path    string
	Content []byte
}

// names holds the container and network names of a sandbox, as made by
// [namesOf].
type names struct {
	Agent  string
	Proxy  string
	Net    string
	Egress string
}

// namesOf returns the names of the containers and networks of the sandbox
// name.
func namesOf(name string) names {
	base := "dwoe-" + name
	return names{
		Agent:  base + "-agent",
		Proxy:  base + "-proxy",
		Net:    base + "-net",
		Egress: base + "-egress",
	}
}

// plan holds what the runtime creates for a sandbox: the networks, the agent
// container, the optional proxy container, and the host directories and files
// they need.
type plan struct {
	Networks []NetworkConfig
	Dirs     []string
	Files    []hostFile
	// Proxy is nil when the network is open.
	Proxy *ContainerConfig
	Agent ContainerConfig
}

// newPlan returns what to create for spec: the networks, the agent container
// and, unless the network is open, the proxy container with its config files.
// With a proxy, the agent network is internal and only the proxy also joins an
// egress network.
func newPlan(spec sandbox.Spec) (plan, error) {
	n := namesOf(spec.Name)
	network := NetworkConfig{
		Name:     n.Net,
		Subnet:   spec.Network.Subnet,
		Gateway:  spec.Network.Gateway,
		Internal: !spec.Network.Open,
	}
	if spec.Network.Name != "" {
		network.Name = spec.Network.Name
	}

	p := plan{
		Networks: []NetworkConfig{network},
		Agent: ContainerConfig{
			Image:   spec.Image,
			Name:    n.Agent,
			Command: spec.Command,
			Mounts: []Mount{
				{Source: spec.WorkDir, Target: workTarget},
				{Source: spec.LogDir, Target: logTarget},
			},
			NetworkID:  network.Name,
			Resources:  Resources{CPUs: spec.CPUs, Memory: spec.Memory},
			WorkingDir: workTarget,
		},
	}

	env := maps.Clone(spec.Env)
	if env == nil {
		env = map[string]string{}
	}
	if !spec.Network.Open {
		if err := p.addProxy(spec, n, network.Name); err != nil {
			return plan{}, err
		}
		url := fmt.Sprintf("http://%s:%d", n.Proxy, spec.Network.ProxyPort)
		env["HTTP_PROXY"] = url
		env["HTTPS_PROXY"] = url
	}
	for _, key := range slices.Sorted(maps.Keys(env)) {
		p.Agent.Env = append(p.Agent.Env, key+"="+env[key])
	}

	for _, f := range spec.Files {
		host := filepath.Join(spec.Scratch, "files", filepath.FromSlash(f.Path))
		p.Dirs = append(p.Dirs, filepath.Dir(host))
		p.Files = append(p.Files, hostFile{Path: host, Content: f.Content})
		p.Agent.Mounts = append(p.Agent.Mounts, Mount{Source: host, Target: f.Path, ReadOnly: true})
	}

	return p, nil
}

// addProxy adds the proxy container, its egress network and its config files
// to the plan.
func (p *plan) addProxy(spec sandbox.Spec, n names, network string) error {
	squid, err := template.SquidConf(&template.Data{ProxyPort: spec.Network.ProxyPort})
	if err != nil {
		return err
	}
	allowlist, err := template.Allowlist(&template.Data{AllowedDomains: spec.Network.Allow})
	if err != nil {
		return err
	}

	confDir := filepath.Join(spec.Scratch, "proxy")
	logDir := filepath.Join(spec.Scratch, "logs", "proxy")
	squidPath := filepath.Join(confDir, "squid.conf")
	allowlistPath := filepath.Join(confDir, "allowlist.txt")

	p.Networks = append(p.Networks, NetworkConfig{Name: n.Egress})
	p.Dirs = append(p.Dirs, confDir, logDir)
	p.Files = append(p.Files,
		hostFile{Path: squidPath, Content: squid},
		hostFile{Path: allowlistPath, Content: allowlist},
	)
	p.Proxy = &ContainerConfig{
		Image: spec.Network.ProxyImage,
		Name:  n.Proxy,
		Mounts: []Mount{
			{Source: squidPath, Target: "/etc/squid/squid.conf", ReadOnly: true},
			{Source: allowlistPath, Target: "/etc/squid/allowlist.txt", ReadOnly: true},
			{Source: logDir, Target: "/var/log/squid"},
		},
		NetworkID:     network,
		ExtraNetworks: []string{n.Egress},
	}
	return nil
}

// write creates the directories and files of the plan on the host.
func (p *plan) write() error {
	for _, dir := range p.Dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	for _, f := range p.Files {
		if err := os.WriteFile(f.Path, f.Content, 0o644); err != nil {
			return err
		}
	}
	return nil
}
