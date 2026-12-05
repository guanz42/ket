// Package skills embeds the KET CLI navigation and scaffold templates.
package skills

import "embed"

//go:embed README.md templates/*/*.md
var Files embed.FS
