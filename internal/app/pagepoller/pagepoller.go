// Package pagepoller embeds the shared JavaScript poller for the admin pages.
package pagepoller

import (
	_ "embed"
	"html/template"
)

//go:embed poller.js.tmpl
var source string

// Add registers the inline "poller" template in t before the page is rendered.
func Add(t *template.Template) *template.Template {
	return template.Must(t.Parse(source))
}
