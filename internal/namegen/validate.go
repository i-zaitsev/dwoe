// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package namegen

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// MaxNameLength is the most characters a run name or a batch ID may have.
const MaxNameLength = 40

var nameRegex = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Validator collects the errors found in a name by key.
type Validator struct {
	Errors map[string]string
}

// NewValidator returns a validator with no errors.
func NewValidator() *Validator {
	return &Validator{Errors: make(map[string]string)}
}

// Valid reports whether no error was found.
func (v *Validator) Valid() bool {
	return len(v.Errors) == 0
}

// AddError records message under key unless key already has one.
func (v *Validator) AddError(key, message string) {
	if _, exists := v.Errors[key]; !exists {
		v.Errors[key] = message
	}
}

// Check records message under key if ok is false.
func (v *Validator) Check(ok bool, key, message string) {
	if !ok {
		v.AddError(key, message)
	}
}

// MaxLength reports whether value is at most maxLen.
func MaxLength(value, maxLen int) bool {
	return value <= maxLen
}

// MatchesNameRegex reports whether name starts with a letter or a digit and
// holds only letters, digits, dots, underscores and dashes.
func MatchesNameRegex(name string) bool {
	return nameRegex.MatchString(name)
}

// Validate checks name against the naming rule. The error names what is
// checked, as in "invalid workspace name 'x': ...", and lists every problem.
func Validate(what, name string) error {
	v := NewValidator()
	checkName(v, name)
	if v.Valid() {
		return nil
	}
	msgs := make([]string, 0, len(v.Errors))
	for _, key := range slices.Sorted(maps.Keys(v.Errors)) {
		msgs = append(msgs, v.Errors[key])
	}
	return fmt.Errorf("invalid %s '%s': %s", what, name, strings.Join(msgs, "; "))
}

func checkName(v *Validator, name string) {
	if name == "" {
		v.AddError("empty", "must not be empty")
		return
	}
	v.Check(MaxLength(len(name), MaxNameLength), "length",
		fmt.Sprintf("must be at most %d characters", MaxNameLength))
	v.Check(MatchesNameRegex(name), "chars",
		"must start with a letter or digit and hold only letters, digits, '.', '_' and '-'")
}
