// Package skills contains the versioned KET method templates.
package skills

import "embed"

//go:embed SKILL.md knowledge/SKILL.md development/SKILL.md review/SKILL.md templates/*/*
var Files embed.FS
