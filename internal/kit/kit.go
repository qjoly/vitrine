// Package kit embeds the assets served under /_kit/ on the content origin.
package kit

import "embed"

//go:embed assets
var FS embed.FS
