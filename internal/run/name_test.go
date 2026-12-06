// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"testing"

	"github.com/i-zaitsev/pkg/assert"
)

func sequence(names ...string) func() string {
	i := 0
	return func() string {
		name := names[i]
		i++
		return name
	}
}

func TestPickName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		existing  []string
		requested string
		generated []string
		want      string
	}{
		{name: "free", requested: "job", want: "job"},
		{name: "taken", existing: []string{"job"}, requested: "job", want: "job-1"},
		{name: "suffix_collision", existing: []string{"job", "job-2"}, requested: "job", want: "job-1"},
		{name: "next_suffix", existing: []string{"job", "job-1"}, requested: "job", want: "job-2"},
		{name: "prefix_only", existing: []string{"jobs"}, requested: "job", want: "job"},
		{name: "generated", generated: []string{"calm-owl"}, want: "calm-owl"},
		{
			name: "generated_taken", existing: []string{"calm-owl"},
			generated: []string{"calm-owl", "bold-fox"}, want: "bold-fox",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			taken := make(map[string]bool, len(tt.existing))
			for _, name := range tt.existing {
				taken[name] = true
			}

			got := pickName(tt.requested, taken, sequence(tt.generated...))

			assert.Eq(t, got, tt.want)
		})
	}
}
