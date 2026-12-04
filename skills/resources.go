// Package skills contains the versioned KET method templates.
package skills

import "embed"

//go:embed README.md knowledge/SKILL.md development/SKILL.md review/SKILL.md templates/*/*
var Files embed.FS
