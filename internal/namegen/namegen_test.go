// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package namegen

import (
	"strings"
	"testing"

	"github.com/i-zaitsev/pkg/assert"
)

func TestGenerate(t *testing.T) {
	for range 10 {
		name := Generate()
		parts := strings.Split(name, "-")
		assert.Eq(t, len(parts), 3)
		if parts[0] == parts[1] {
			t.Errorf("adjectives should be distinct: %q", name)
		}
		t.Log(name)
	}
}

func TestNewGenerator_sameSeed_sameSequence(t *testing.T) {
	first, second := NewGenerator(7), NewGenerator(7)
	seen := make(map[string]bool)
	for range 5 {
		name := first()
		assert.Eq(t, name, second())
		seen[name] = true
	}
	assert.True(t, len(seen) > 1)
	assert.True(t, NewGenerator(7)() != NewGenerator(8)())
}
