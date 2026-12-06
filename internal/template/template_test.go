// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package template

import (
	"testing"

	"github.com/i-zaitsev/pkg/assert"
)

func TestTemplate_SquidConf(t *testing.T) {
	t.Parallel()
	data := Data{
		ProxyPort: 3128,
	}
	out, err := SquidConf(&data)
	assert.ErrVal(t, err).Nil().Fatal()
	s := string(out)
	assert.ContainsAll(t, s, "http_port 3128", "acl allowlist dstdomain", "http_access deny all")
}

func TestTemplate_SettingsJSON(t *testing.T) {
	t.Parallel()
	data := Data{
		Permissions: []string{
			"Bash(git:*)",
			"Read(./**)",
			"Write(./src/**)",
		},
	}
	out, err := SettingsJSON(&data)
	assert.ErrVal(t, err).Nil().Fatal()
	s := string(out)
	assert.ContainsAll(t, s, data.Permissions...)
	assert.Contains(t, s, `"permissions"`)
	assert.Contains(t, s, `"allow"`)
}

func TestTemplate_GuidelinesMD(t *testing.T) {
	t.Parallel()
	data := Data{
		AllowedDomains: []string{
			"registry.npmjs.org",
			"github.com",
			"developer.mozilla.org",
		},
	}
	out, err := GuidelinesMD(&data)
	assert.ErrVal(t, err).Nil().Fatal()
	s := string(out)
	assert.ContainsAll(t, s, data.AllowedDomains...)
	assert.Contains(t, s, "Autonomous Operation Mode")
	assert.Contains(t, s, "ALLOWLISTED DOMAINS")
}

func TestTemplate_Allowlist(t *testing.T) {
	t.Parallel()
	data := Data{
		AllowedDomains: []string{
			".npmjs.org",
			".github.com",
			"developer.mozilla.org",
		},
	}
	out, err := Allowlist(&data)
	assert.ErrVal(t, err).Nil().Fatal()
	s := string(out)
	assert.ContainsAll(t, s, data.AllowedDomains...)
}
