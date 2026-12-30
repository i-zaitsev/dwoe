// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package template renders embedded Go templates for container configuration files.
package template

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"text/template"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

var (
	squidConfTmpl    = template.Must(template.ParseFS(templateFS, "templates/squid.conf.tmpl"))
	allowlistTmpl    = template.Must(template.ParseFS(templateFS, "templates/allowlist.txt.tmpl"))
	settingsJSONTmpl = template.Must(template.New("settings.json.tmpl").
				Funcs(template.FuncMap{"json": jsonValue}).
				ParseFS(templateFS, "templates/settings.json.tmpl"))
	guidelinesMDTmpl = template.Must(template.ParseFS(templateFS, "templates/CLAUDE.md.tmpl"))
)

// Data holds the values passed to all workspace templates.
type Data struct {
	ProxyPort      int
	AllowedDomains []string
	Permissions    []string
}

// SquidConf renders the Squid proxy configuration.
func SquidConf(data *Data) ([]byte, error) {
	return render(squidConfTmpl, data)
}

// Allowlist renders the proxy domain allowlist.
func Allowlist(data *Data) ([]byte, error) {
	return render(allowlistTmpl, data)
}

// SettingsJSON renders the Claude Code settings file.
func SettingsJSON(data *Data) ([]byte, error) {
	return render(settingsJSONTmpl, data)
}

// GuidelinesMD renders the CLAUDE.md guidelines file.
func GuidelinesMD(data *Data) ([]byte, error) {
	return render(guidelinesMDTmpl, data)
}

// jsonValue returns v encoded as JSON, for use inside a JSON template.
func jsonValue(v any) (string, error) {
	data, err := json.Marshal(v)
	return string(data), err
}

func render(tmpl *template.Template, data *Data) ([]byte, error) {
	slog.Debug("template: render", "name", tmpl.Name())
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("template %s: %w", tmpl.Name(), err)
	}
	return buf.Bytes(), nil
}
