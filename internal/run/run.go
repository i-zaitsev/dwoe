// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"

	"github.com/docker/go-units"
	"github.com/i-zaitsev/dwoe/internal/agent"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/dwoe/internal/task"
	"github.com/i-zaitsev/dwoe/internal/template"
)

// Run is a [Record] together with the task it executes.
type Run struct {
	*Record
	Task *task.Config `json:"Config"`
	// Done is set by [Runner.FindOrCreate] when the run is completed and its
	// task is unchanged.
	Done bool
}

// SandboxSpec returns the description of the sandbox that executes the run:
// the agent command, environment and files, the run directories, the resource
// limits and the network policy. Values of the host environment are read with
// lookup.
func (r *Run) SandboxSpec(lookup func(string) string) (sandbox.Spec, error) {
	cpus, memory, err := parseResources(r.Task.Resources)
	if err != nil {
		return sandbox.Spec{}, err
	}
	in, err := r.agentInput()
	if err != nil {
		return sandbox.Spec{}, err
	}
	launch, err := agent.NewLaunch(r.Task.Agent, in, lookup)
	if err != nil {
		return sandbox.Spec{}, err
	}

	env := map[string]string{
		"WORKSPACE_ID":   r.ID,
		"WORKSPACE_NAME": r.Name,
		"GIT_USER_NAME":  r.Task.Git.Name,
		"GIT_USER_EMAIL": r.Task.Git.Email,
	}
	maps.Copy(env, launch.Env)

	var files []sandbox.File
	for _, f := range launch.Files {
		files = append(files, sandbox.File{Path: f.Path, Content: f.Content})
	}

	return sandbox.Spec{
		Name:    r.sandboxName(),
		Image:   r.Task.Agent.Image,
		Command: launch.Command,
		Env:     env,
		WorkDir: r.Dir().Work(),
		LogDir:  r.Dir().Logs(),
		Scratch: r.BasePath,
		Files:   files,
		CPUs:    cpus,
		Memory:  memory,
		Network: network(r.Task),
	}, nil
}

// agentInput returns the guidelines of the task and its prompt and spec files,
// read from the run directory.
func (r *Run) agentInput() (agent.Input, error) {
	guidelines, err := template.GuidelinesMD(&template.Data{
		AllowedDomains: slices.Concat(r.Task.Network.Proxy.AllowList, r.Task.Network.AllowListExtra),
	})
	if err != nil {
		return agent.Input{}, err
	}
	in := agent.Input{
		Guidelines: guidelines,
		PromptFile: r.Task.Source.PromptFile,
		SpecFile:   r.Task.Source.SpecFile,
	}
	for _, name := range []string{r.Task.Source.PromptFile, r.Task.Source.SpecFile} {
		if name == "" {
			continue
		}
		data, errRead := os.ReadFile(r.Dir().TaskFile(name))
		if errRead != nil {
			return agent.Input{}, fmt.Errorf("task file: %w", errRead)
		}
		in.Files = append(in.Files, agent.File{Path: name, Content: data})
	}
	return in, nil
}

// sandboxName returns the name of the sandbox of the run: the run name and the
// first eight characters of its ID.
func (r *Run) sandboxName() string {
	return r.Name + "-" + r.ID[:min(8, len(r.ID))]
}

// network returns the network policy of the task.
// With the proxy disabled the network is open.
// Otherwise, the policy lists the allowed domains and the proxy image and port,
// with defaults applied.
func network(cfg *task.Config) sandbox.Network {
	net := sandbox.Network{
		Name:    cfg.Network.Name,
		Subnet:  cfg.Network.Subnet,
		Gateway: cfg.Network.Gateway,
	}
	if cfg.NoProxy {
		net.Open = true
		return net
	}
	proxy := cfg.Network.Proxy
	net.Allow = slices.Concat(proxy.AllowList, cfg.Network.AllowListExtra)
	net.ProxyImage = proxy.Image
	if net.ProxyImage == "" {
		net.ProxyImage = task.DefaultProxyImage
	}
	net.ProxyPort = proxy.Port
	if net.ProxyPort == 0 {
		net.ProxyPort = task.DefaultProxyPort
	}
	return net
}

// parseResources returns the CPU and memory limits of res as numbers. Empty
// values mean no limit.
func parseResources(res *task.Resources) (cpus float64, memory int64, err error) {
	if res == nil {
		return 0, 0, nil
	}
	if res.CPU != "" {
		if cpus, err = strconv.ParseFloat(res.CPU, 64); err != nil {
			return 0, 0, fmt.Errorf("resources: cpu %q: %w", res.CPU, err)
		}
	}
	if res.Memory != "" {
		if memory, err = units.RAMInBytes(res.Memory); err != nil {
			return 0, 0, fmt.Errorf("resources: memory %q: %w", res.Memory, err)
		}
	}
	return cpus, memory, nil
}
