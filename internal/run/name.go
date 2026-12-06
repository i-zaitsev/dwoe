// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import "fmt"

// pickName returns a name that is not in taken. An empty requested name is
// replaced by generated ones until one is free. A taken requested name gets
// the first free suffix, so "job" becomes "job-1".
func pickName(requested string, taken map[string]bool, generate func() string) string {
	if requested == "" {
		for {
			if name := generate(); !taken[name] {
				return name
			}
		}
	}
	if !taken[requested] {
		return requested
	}
	for n := 1; ; n++ {
		candidate := fmt.Sprintf("%s-%d", requested, n)
		if !taken[candidate] {
			return candidate
		}
	}
}
