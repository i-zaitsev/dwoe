// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/i-zaitsev/dwoe/internal/sandbox"
	"github.com/i-zaitsev/pkg/assert"
)

var (
	errBoom    = errors.New("boom")
	errMissing = fmt.Errorf("no such object: %w", cerrdefs.ErrNotFound)
	testNames  = namesOf("job")
)

type recorder struct {
	ops       []op
	cancelled []bool
	fail      func(o op) error
}

func (r *recorder) exec(ctx context.Context, o op) error {
	r.ops = append(r.ops, o)
	r.cancelled = append(r.cancelled, ctx.Err() != nil)
	if r.fail != nil {
		return r.fail(o)
	}
	return nil
}

func (r *recorder) done() []string {
	out := make([]string, len(r.ops))
	for i, o := range r.ops {
		out[i] = o.Kind.String() + " " + o.Name
	}
	return out
}

func failOn(kind opKind, name string, err error) func(op) error {
	return func(o op) error {
		if o.Kind == kind && o.Name == name {
			return err
		}
		return nil
	}
}

func filteredPlan(t *testing.T) plan {
	t.Helper()
	p, err := newPlan(sandbox.Spec{
		Name:    "job",
		Image:   "agent:test",
		WorkDir: "/data/ws/workspace",
		LogDir:  "/data/ws/logs/agent",
		Scratch: "/data/ws",
		Network: sandbox.Network{Allow: []string{"example.com"}, ProxyImage: "proxy:test", ProxyPort: 3128},
	})
	assert.ErrVal(t, err).Nil().Fatal()
	return p
}

var (
	wantStart = []string{
		"network dwoe-job-net",
		"network dwoe-job-egress",
		"create dwoe-job-proxy",
		"start dwoe-job-proxy",
		"create dwoe-job-agent",
		"start dwoe-job-agent",
	}
	wantRemove = []string{
		"remove dwoe-job-agent",
		"remove dwoe-job-proxy",
		"remove network dwoe-job-net",
		"remove network dwoe-job-egress",
	}
)

func TestPlan_startOps(t *testing.T) {
	t.Parallel()

	t.Run("filtered", func(t *testing.T) {
		t.Parallel()
		p := filteredPlan(t)

		ops := p.startOps()

		assert.NoDiff(t, []op{
			{Kind: opNetwork, Name: "dwoe-job-net", Network: &p.Networks[0]},
			{Kind: opNetwork, Name: "dwoe-job-egress", Network: &p.Networks[1]},
			{Kind: opCreate, Name: "dwoe-job-proxy", Container: p.Proxy},
			{Kind: opStart, Name: "dwoe-job-proxy"},
			{Kind: opCreate, Name: "dwoe-job-agent", Container: &p.Agent},
			{Kind: opStart, Name: "dwoe-job-agent"},
		}, ops)
	})

	t.Run("open", func(t *testing.T) {
		t.Parallel()
		p, err := newPlan(sandbox.Spec{Name: "job", Network: sandbox.Network{Open: true, Name: "shared"}})
		assert.ErrVal(t, err).Nil().Fatal()
		rec := new(recorder)

		assert.ErrVal(t, apply(context.Background(), p.startOps(), rec.exec)).Nil().Fatal()

		assert.NoDiff(t, []string{
			"network shared",
			"create dwoe-job-agent",
			"start dwoe-job-agent",
		}, rec.done())
	})
}

func TestRemoveOps_onlyOwnNames(t *testing.T) {
	t.Parallel()

	rec := new(recorder)

	assert.ErrVal(t, removeAll(context.Background(), testNames, rec.exec)).Nil().Fatal()

	assert.NoDiff(t, wantRemove, rec.done())
}

func TestApply_stopsAtFirstFailure(t *testing.T) {
	t.Parallel()

	rec := &recorder{fail: failOn(opCreate, testNames.Proxy, errBoom)}

	err := apply(context.Background(), filteredPlan(t).startOps(), rec.exec)

	assert.ErrVal(t, err).Is(errBoom).Contains("create dwoe-job-proxy").Fatal()
	assert.NoDiff(t, wantStart[:3], rec.done())
}

func TestApply_optional(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		optional bool
		err      error
		wantErr  error
	}{
		{"required_missing_fails", false, errMissing, cerrdefs.ErrNotFound},
		{"optional_missing_is_skipped", true, errMissing, nil},
		{"optional_other_error_fails", true, errBoom, errBoom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ops := []op{
				{Kind: opStop, Name: "a", Optional: tt.optional},
				{Kind: opStop, Name: "b"},
			}
			rec := &recorder{fail: failOn(opStop, "a", tt.err)}

			err := apply(context.Background(), ops, rec.exec)

			if tt.wantErr == nil {
				assert.ErrVal(t, err).Nil().Fatal()
				assert.Len(t, rec.ops, 2)
				return
			}
			assert.ErrVal(t, err).Is(tt.wantErr).Fatal()
			assert.Len(t, rec.ops, 1)
		})
	}
}

func TestStart(t *testing.T) {
	t.Parallel()

	rec := new(recorder)

	err := start(context.Background(), filteredPlan(t), testNames, rec.exec)

	assert.ErrVal(t, err).Nil().Fatal()
	assert.NoDiff(t, wantStart, rec.done())
}

func TestStart_failure_removesEverythingOwned(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		kind   opKind
		on     string
		reach  int
		wantIn string
	}{
		{"egress_network", opNetwork, testNames.Egress, 2, "network dwoe-job-egress"},
		{"proxy_create", opCreate, testNames.Proxy, 3, "create dwoe-job-proxy"},
		{"proxy_start", opStart, testNames.Proxy, 4, "start dwoe-job-proxy"},
		{"agent_create", opCreate, testNames.Agent, 5, "create dwoe-job-agent"},
		{"agent_start", opStart, testNames.Agent, 6, "start dwoe-job-agent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{fail: failOn(tt.kind, tt.on, errBoom)}

			err := start(context.Background(), filteredPlan(t), testNames, rec.exec)

			assert.ErrVal(t, err).Is(errBoom).Contains(tt.wantIn).Fatal()
			want := append(append([]string{}, wantStart[:tt.reach]...), wantRemove...)
			assert.NoDiff(t, want, rec.done())
		})
	}
}

func TestStart_nameTaken_removesNothing(t *testing.T) {
	t.Parallel()

	taken := fmt.Errorf("name in use: %w", cerrdefs.ErrConflict)
	tests := []struct {
		name  string
		on    string
		reach int
	}{
		{"proxy", testNames.Proxy, 3},
		{"agent", testNames.Agent, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{fail: failOn(opCreate, tt.on, taken)}

			err := start(context.Background(), filteredPlan(t), testNames, rec.exec)

			assert.ErrVal(t, err).Is(sandbox.ErrExists).Fatal()
			assert.NoDiff(t, wantStart[:tt.reach], rec.done())
		})
	}
}

func TestStart_cancelled_stillRemoves(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	rec := new(recorder)
	rec.fail = func(o op) error {
		if o.Kind == opStart && o.Name == testNames.Agent {
			cancel()
			return context.Canceled
		}
		return nil
	}

	err := start(ctx, filteredPlan(t), testNames, rec.exec)

	assert.ErrVal(t, err).Is(context.Canceled).Fatal()
	assert.NoDiff(t, append(append([]string{}, wantStart...), wantRemove...), rec.done())
	for i := len(wantStart); i < len(rec.ops); i++ {
		assert.False(t, rec.cancelled[i])
	}
}

func TestStop(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		fail    func(op) error
		wantErr error
		wantOps []string
	}{
		{
			name:    "agent_then_proxy",
			wantOps: []string{"stop dwoe-job-agent", "stop dwoe-job-proxy"},
		},
		{
			name:    "missing_agent_is_not_found",
			fail:    failOn(opStop, testNames.Agent, errMissing),
			wantErr: sandbox.ErrNotFound,
			wantOps: []string{"stop dwoe-job-agent"},
		},
		{
			name:    "agent_failure_is_reported",
			fail:    failOn(opStop, testNames.Agent, errBoom),
			wantErr: errBoom,
			wantOps: []string{"stop dwoe-job-agent"},
		},
		{
			name:    "missing_proxy_is_fine",
			fail:    failOn(opStop, testNames.Proxy, errMissing),
			wantOps: []string{"stop dwoe-job-agent", "stop dwoe-job-proxy"},
		},
		{
			name:    "proxy_failure_is_tolerated",
			fail:    failOn(opStop, testNames.Proxy, errBoom),
			wantOps: []string{"stop dwoe-job-agent", "stop dwoe-job-proxy"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{fail: tt.fail}

			err := stop(context.Background(), "job", time.Minute, rec.exec)

			if tt.wantErr == nil {
				assert.ErrVal(t, err).Nil().Fatal()
			} else {
				assert.ErrVal(t, err).Is(tt.wantErr).Fatal()
			}
			assert.NoDiff(t, tt.wantOps, rec.done())
			assert.Eq(t, rec.ops[0].Timeout, time.Minute)
		})
	}
}

func TestRemoveAll(t *testing.T) {
	t.Parallel()

	t.Run("nothing_exists", func(t *testing.T) {
		t.Parallel()
		rec := &recorder{fail: func(op) error { return errMissing }}

		assert.ErrVal(t, removeAll(context.Background(), testNames, rec.exec)).Nil().Fatal()
		assert.NoDiff(t, wantRemove, rec.done())
	})

	t.Run("failure_is_reported_and_the_rest_is_still_removed", func(t *testing.T) {
		t.Parallel()
		rec := &recorder{fail: failOn(opRemove, testNames.Agent, errBoom)}

		err := removeAll(context.Background(), testNames, rec.exec)

		assert.ErrVal(t, err).Is(errBoom).Fatal()
		assert.NoDiff(t, wantRemove, rec.done())
	})
}
