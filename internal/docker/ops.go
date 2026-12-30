// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
)

// proxyStopTimeout is the grace period a proxy gets to stop before it is
// killed.
const proxyStopTimeout = 5 * time.Second

// opKind is the kind of Docker action that an [op] performs.
type opKind int

// opNetwork through opRemoveNetwork are the kinds of [op].
const (
	opNetwork opKind = iota
	opCreate
	opStart
	opStop
	opRemove
	opRemoveNetwork
)

// String returns the name of the operation kind, as used in errors.
func (k opKind) String() string {
	switch k {
	case opNetwork:
		return "network"
	case opCreate:
		return "create"
	case opStart:
		return "start"
	case opStop:
		return "stop"
	case opRemove:
		return "remove"
	case opRemoveNetwork:
		return "remove network"
	}
	return "unknown"
}

// op is one Docker action on the container or network named by Name.
type op struct {
	Kind      opKind
	Name      string
	Network   *NetworkConfig
	Container *ContainerConfig
	Timeout   time.Duration
	// Optional is set when a not-found error of this operation is ignored.
	Optional bool
}

// execFunc executes one [op] and returns its error.
type execFunc func(ctx context.Context, o op) error

// startOps returns the operations that create the networks and then create and
// start the proxy and the agent, in that order.
func (p plan) startOps() []op {
	var ops []op
	for i := range p.Networks {
		ops = append(ops, op{Kind: opNetwork, Name: p.Networks[i].Name, Network: &p.Networks[i]})
	}
	if p.Proxy != nil {
		ops = append(ops,
			op{Kind: opCreate, Name: p.Proxy.Name, Container: p.Proxy},
			op{Kind: opStart, Name: p.Proxy.Name},
		)
	}
	return append(ops,
		op{Kind: opCreate, Name: p.Agent.Name, Container: &p.Agent},
		op{Kind: opStart, Name: p.Agent.Name},
	)
}

// removeOps returns the operations that remove the containers and networks
// named in n. Missing ones are skipped.
func removeOps(n names) []op {
	return []op{
		{Kind: opRemove, Name: n.Agent, Optional: true},
		{Kind: opRemove, Name: n.Proxy, Optional: true},
		{Kind: opRemoveNetwork, Name: n.Net, Optional: true},
		{Kind: opRemoveNetwork, Name: n.Egress, Optional: true},
	}
}

// run executes the operation o with exec. A not-found error of an optional
// operation is ignored.
func run(ctx context.Context, o op, exec execFunc) error {
	err := exec(ctx, o)
	if err == nil || (o.Optional && cerrdefs.IsNotFound(err)) {
		return nil
	}
	return fmt.Errorf("%s %s: %w", o.Kind, o.Name, err)
}

// apply executes ops in order and stops at the first failure.
func apply(ctx context.Context, ops []op, exec execFunc) error {
	for _, o := range ops {
		if err := run(ctx, o, exec); err != nil {
			return err
		}
	}
	return nil
}

// start executes the start operations of p. After a failure it removes
// everything named in n, even if ctx is done, and returns the failure. A name
// that is taken belongs to another start of the same sandbox: nothing is
// removed then, and the failure is a [sandbox.ErrExists].
func start(ctx context.Context, p plan, n names, exec execFunc) error {
	err := apply(ctx, p.startOps(), exec)
	if err == nil {
		return nil
	}
	if cerrdefs.IsConflict(err) {
		return fmt.Errorf("%w: %w", sandbox.ErrExists, err)
	}
	if errUndo := removeAll(context.WithoutCancel(ctx), n, exec); errUndo != nil {
		slog.Warn("sandbox: undo start", "err", errUndo)
	}
	return err
}

// stop stops the agent and then the proxy of the sandbox name. A missing agent
// is a [sandbox.ErrNotFound]. A proxy that is missing or fails to stop is not
// an error.
func stop(ctx context.Context, name string, timeout time.Duration, exec execFunc) error {
	n := namesOf(name)
	if err := run(ctx, op{Kind: opStop, Name: n.Agent, Timeout: timeout}, exec); err != nil {
		return wrap(name, err)
	}
	proxy := op{Kind: opStop, Name: n.Proxy, Timeout: proxyStopTimeout, Optional: true}
	if err := run(ctx, proxy, exec); err != nil {
		slog.Warn("sandbox: stop proxy", "name", name, "err", err)
	}
	return nil
}

// removeAll removes the containers and networks named in n. It tries all of
// them and returns the failures together.
func removeAll(ctx context.Context, n names, exec execFunc) error {
	var errs []error
	for _, o := range removeOps(n) {
		errs = append(errs, run(ctx, o, exec))
	}
	return errors.Join(errs...)
}
