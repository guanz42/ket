package doc

import (
	"fmt"
	"path"
	"strings"
	"unicode"

	"ket/internal/pathguard"
)

func ValidateGlob(pattern string) error {
	if !pathguard.Valid(pattern) || pattern == "." || strings.ContainsFunc(pattern, unicode.IsControl) {
		return fmt.Errorf("invalid relative POSIX glob %q", pattern)
	}
	for part := range strings.SplitSeq(pattern, "/") {
		if _, err := path.Match(part, ""); err != nil {
			return fmt.Errorf("invalid glob %q: %w", pattern, err)
		}
	}
	return nil
}

func Match(pattern, file string) bool {
	if pattern == "**" {
		return true
	}
	if file == "**" {
		return false
	}
	if !strings.ContainsAny(pattern, "*?[") {
		return pattern == file
	}
	patternParts, fileParts := strings.Split(pattern, "/"), strings.Split(file, "/")
	var p, f, retry int
	star := -1
	for f < len(fileParts) {
		if p < len(patternParts) && patternParts[p] == "**" {
			star, retry = p, f
			p++
			continue
		}
		if p < len(patternParts) {
			if matched, _ := path.Match(patternParts[p], fileParts[f]); matched {
				p++
				f++
				continue
			}
		}
		if star < 0 {
			return false
		}
		retry++
		p, f = star+1, retry
	}
	for p < len(patternParts) && patternParts[p] == "**" {
		p++
	}
	return p == len(patternParts)
}

func Specificity(pattern string) int {
	if pattern == "**" {
		return 0
	}
	if !strings.ContainsAny(pattern, "*?[") {
		return 1 << 30
	}
	score := 1
	for part := range strings.SplitSeq(pattern, "/") {
		if part == "**" {
			continue
		}
		if !strings.ContainsAny(part, "*?[") {
			score += len(part) + 4
			continue
		}
		score += len(part) - strings.Count(part, "*") - strings.Count(part, "?")
	}
	return score
}
