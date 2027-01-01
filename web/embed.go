// Package web serves the Kanban web UI (SSR + HTMX) and mounts the MCP
// endpoint. Templates and static assets are embedded.
package web

import (
	"embed"
	"html/template"
	"io/fs"
	"strings"
	"time"

	"agentsboard/internal/i18n"
	"agentsboard/internal/service"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Static is the /static file tree.
var Static fs.FS

// Tmpl holds all parsed templates.
var Tmpl *template.Template

func init() {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	Static = sub
	funcMap := template.FuncMap{
		"percent":   func(f float64) int { return int(f*100 + 0.5) },
		"sub":       func(a, b int) int { return a - b },
		"plus":      func(a, b int) int { return a + b },
		"descTitle": service.DescTitle,
		"descSubs":  service.DescSubs,
		"dateUI": func(t *time.Time) string {
			if t == nil {
				return ""
			}
			return t.Local().Format("2006-01-02")
		},
		"dateInput": func(t *time.Time) string {
			if t == nil {
				return ""
			}
			return t.Local().Format("2006-01-02")
		},
		"eq":     func(a, b any) bool { return a == b },
		"hasVal": func(s string) bool { return strings.TrimSpace(s) != "" },
		"i18n":   func(lang, key string) string { return i18n.T(lang, key) },
	}
	Tmpl = template.Must(template.New("").Funcs(funcMap).ParseFS(templateFS, "templates/*.html"))
}
