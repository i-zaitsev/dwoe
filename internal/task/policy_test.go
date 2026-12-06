// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package task

import (
	"testing"

	"github.com/i-zaitsev/pkg/assert"
	"gopkg.in/yaml.v3"
)

func TestContinuePolicy_UnmarshalYAML(t *testing.T) {
	t.Parallel()
	tests := []struct {
		yaml    string
		want    ContinuePolicy
		wantErr bool
	}{
		{`continue_policy: ""`, ContinuePolicyDefault, false},
		{`continue_policy: default`, ContinuePolicyDefault, false},
		{`continue_policy: restart`, ContinuePolicyRestart, false},
		{`continue_policy: resume`, ContinuePolicyResume, false},
		{`continue_policy: bogus`, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.yaml, func(t *testing.T) {
			t.Parallel()
			var cfg Config
			err := yaml.Unmarshal([]byte(tt.yaml), &cfg)
			if tt.wantErr {
				assert.ErrVal(t, err).NotNil().Fatal()
				return
			}
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Eq(t, cfg.ContinuePolicy, tt.want)
		})
	}
}

func TestContinuePolicy_MarshalYAML(t *testing.T) {
	t.Parallel()
	tests := []struct {
		policy ContinuePolicy
		want   string
	}{
		{ContinuePolicyRestart, "continue_policy: restart"},
		{ContinuePolicyResume, "continue_policy: resume"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			cfg := Config{ContinuePolicy: tt.policy}
			data, err := yaml.Marshal(&cfg)
			assert.ErrVal(t, err).Nil().Fatal()
			assert.Contains(t, string(data), tt.want)
		})
	}
}

func TestContinuePolicy_MarshalYAML_DefaultOmitted(t *testing.T) {
	t.Parallel()
	cfg := Config{ContinuePolicy: ContinuePolicyDefault}
	data, err := yaml.Marshal(&cfg)
	assert.ErrVal(t, err).Nil().Fatal()
	assert.ContainsNone(t, string(data), "continue_policy")
}

func TestContinuePolicy_RoundTrip(t *testing.T) {
	t.Parallel()
	for _, policy := range []ContinuePolicy{
		ContinuePolicyDefault,
		ContinuePolicyRestart,
		ContinuePolicyResume,
	} {
		cfg := Config{ContinuePolicy: policy, Source: Source{LocalPath: "/tmp"}}
		data, err := yaml.Marshal(&cfg)
		assert.ErrVal(t, err).Nil().Fatal()

		var got Config
		assert.ErrVal(t, yaml.Unmarshal(data, &got)).Nil().Fatal()
		assert.Eq(t, got.ContinuePolicy, policy)
	}
}
