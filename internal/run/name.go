// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package run

import (
	"fmt"

	"github.com/i-zaitsev/dwoe/internal/namegen"
)

// pickName returns a name that is not in taken. An empty requested name is
// replaced by generated ones until one is free. A taken requested name gets
// the first free suffix, so "job" becomes "job-1". A taken name within the
// length limit is cut so that it fits the limit with its suffix.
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
		suffix := fmt.Sprintf("-%d", n)
		base := requested
		if len(base) <= namegen.MaxNameLength {
			base = base[:min(len(base), namegen.MaxNameLength-len(suffix))]
		}
		if candidate := base + suffix; !taken[candidate] {
			return candidate
		}
	}
}
