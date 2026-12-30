// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package namegen generates random human-readable names for workspaces.
package namegen

import (
	"math/rand/v2"
)

// Generate returns a random name in the form "adjective-adjective-noun".
func Generate() string {
	return generate(rand.IntN)
}

// NewGenerator returns a function that generates the same sequence of names
// for the same seed.
func NewGenerator(seed uint64) func() string {
	r := rand.New(rand.NewPCG(seed, seed))
	return func() string { return generate(r.IntN) }
}

// generate builds a name from random numbers below n that intN returns.
func generate(intN func(n int) int) string {
	i := intN(len(adjectives))
	j := intN(len(adjectives) - 1)
	if j >= i {
		j++
	}
	n := nouns[intN(len(nouns))]
	return adjectives[i] + "-" + adjectives[j] + "-" + n
}
