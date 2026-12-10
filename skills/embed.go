// Package skills embeds the agent skill served at /api/skill.zip.
package skills

import "embed"

//go:embed all:vitrine
var FS embed.FS
