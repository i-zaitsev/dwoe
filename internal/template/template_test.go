// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package template

import (
	"encoding/json"
	"strings"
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

func TestTemplate_SettingsJSON_isValidJSON(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		permissions []string
	}{
		{"none", nil},
		{"plain", []string{"Bash(git:*)", "Read(./**)"}},
		{"quotes_and_backslashes", []string{`Bash(git log --format="%H")`, `Read(C:\src\**)`}},
		{"control_characters", []string{"Bash(printf 'a\tb\n')"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := SettingsJSON(&Data{Permissions: tt.permissions})
			assert.ErrVal(t, err).Nil().Fatal()

			var got struct {
				Permissions struct {
					Allow []string `json:"allow"`
				} `json:"permissions"`
			}
			assert.ErrVal(t, json.Unmarshal(out, &got)).Nil().Fatal()
			assert.Len(t, got.Permissions.Allow, len(tt.permissions))
			for i, want := range tt.permissions {
				assert.Eq(t, got.Permissions.Allow[i], want)
			}
		})
	}
}

func TestTemplate_SquidConf_tunnelsOnlyToTLSPorts(t *testing.T) {
	t.Parallel()
	out, err := SquidConf(&Data{ProxyPort: 3128})
	assert.ErrVal(t, err).Nil().Fatal()
	s := string(out)

	deny := strings.Index(s, "http_access deny CONNECT !SSL_ports")
	allow := strings.Index(s, "http_access allow")
	assert.True(t, deny >= 0)
	assert.True(t, deny < allow)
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
	assert.Contains(t, s, "Commit all your work before you finish: what is not committed is not in the patches")
	assert.Contains(t, s, "the task files in `/task`")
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
