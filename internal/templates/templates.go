// Package templates embeds the built-in templates seeded on first start.
package templates

import "embed"

//go:embed all:data
var FS embed.FS
