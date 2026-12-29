// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package namegen

import (
	"strings"
	"testing"

	"github.com/i-zaitsev/pkg/assert"
)

func TestValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		valid bool
	}{
		{name: "one_letter", input: "a", valid: true},
		{name: "word", input: "slugify", valid: true},
		{name: "dash_digit", input: "task-1", valid: true},
		{name: "dot_underscore", input: "v1.2_x", valid: true},
		{name: "max_length", input: strings.Repeat("a", MaxNameLength), valid: true},
		{name: "generated", input: Generate(), valid: true},
		{name: "longest_generated", input: "nimble-plucky-pelican", valid: true},
		{name: "uuid", input: "0f8fad5b-d9cb-469f-a165-70867728950e", valid: true},
		{name: "empty", input: ""},
		{name: "current_dir", input: "."},
		{name: "parent_dir", input: ".."},
		{name: "slash", input: "a/b"},
		{name: "space", input: "a b"},
		{name: "hidden", input: ".hidden"},
		{name: "leading_dash", input: "-x"},
		{name: "leading_underscore", input: "_x"},
		{name: "too_long", input: strings.Repeat("a", MaxNameLength+1)},
		{name: "newline", input: "a\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := Validate("workspace name", tt.input)

			if tt.valid {
				assert.ErrVal(t, err).Nil()
				return
			}
			assert.ErrVal(t, err).NotNil().Fatal()
			assert.True(t, strings.HasPrefix(err.Error(), "invalid workspace name '"+tt.input+"': "))
		})
	}
}

func TestValidate_tooLongAndBadChar_reportsBoth(t *testing.T) {
	t.Parallel()
	name := strings.Repeat("a", MaxNameLength) + "/b"

	v := NewValidator()
	checkName(v, name)

	assert.Eq(t, len(v.Errors), 2)
	err := Validate("workspace name", name)
	assert.ErrVal(t, err).NotNil().Fatal()
	assert.Contains(t, err.Error(), v.Errors["length"])
	assert.Contains(t, err.Error(), v.Errors["chars"])
}

func TestValidator_AddError_keepsFirstMessage(t *testing.T) {
	t.Parallel()
	v := NewValidator()
	assert.True(t, v.Valid())

	v.Check(true, "a", "never")
	v.AddError("b", "first")
	v.AddError("b", "second")

	assert.False(t, v.Valid())
	assert.Eq(t, len(v.Errors), 1)
	assert.Eq(t, v.Errors["b"], "first")
}
