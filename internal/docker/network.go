// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package docker

// NetworkConfig holds the parameters for creating a Docker network.
type NetworkConfig struct {
	Name    string
	Subnet  string
	Gateway string
	// Internal is set when the network has no route outside.
	Internal bool
}
