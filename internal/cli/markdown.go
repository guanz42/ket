package cli

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"ket/internal/pathguard"
)

type documentLink struct {
	Raw      string
	Path     string
	Err      error
	External bool
}

func markdownLinks(name string, document []byte) []documentLink {
	root := goldmark.DefaultParser().Parse(text.NewReader(document))
	links := []documentLink{}
	seen := map[string]bool{}
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		link, ok := node.(*ast.Link)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		raw := string(util.ResolveNumericReferences(util.ResolveEntityNames(util.UnescapePunctuations(link.Destination))))
		if seen[raw] {
			return ast.WalkContinue, nil
		}
		seen[raw] = true
		target, err := relativeLink(name, raw)
		external := isExternal(raw)
		if target != "" || err != nil || external {
			links = append(links, documentLink{Raw: raw, Path: target, Err: err, External: external})
		}
		return ast.WalkContinue, nil
	})
	slices.SortFunc(links, func(a, b documentLink) int {
		return strings.Compare(a.Path+"\x00"+a.Raw, b.Path+"\x00"+b.Raw)
	})
	return links
}

func relativeLink(name, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid Markdown link %q", raw)
	}
	if isExternal(raw) {
		return "", nil
	}
	if u.IsAbs() || u.Host != "" || strings.HasPrefix(u.Path, "/") || strings.ContainsAny(u.Path, "\\\x00\r\n\t") {
		return "", fmt.Errorf("expected a relative project link, got %q", raw)
	}
	if u.Path == "" {
		return "", nil
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if strings.EqualFold(segment, ".git") {
			return "", errors.New("Markdown link points into Git metadata")
		}
	}
	target := path.Join(path.Dir(name), u.Path)
	if !pathguard.Valid(target) || target == "." {
		return "", fmt.Errorf("Markdown link %q leaves the knowledge root", raw)
	}
	return target, nil
}

func isExternal(raw string) bool {
	raw = strings.ToLower(raw)
	return strings.HasPrefix(raw, "https:") || strings.HasPrefix(raw, "http:") ||
		strings.HasPrefix(raw, "mailto:") || strings.HasPrefix(raw, "//")
}

func markdownFile(name string) bool {
	return strings.EqualFold(path.Ext(name), ".md")
}

func validText(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for _, r := range string(data) {
		if unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' {
			return false
		}
	}
	return true
}

func (cfg configuration) historical(name string) bool {
	if inside(name, cfg.Knowledge.Archive) {
		return true
	}
	for _, pattern := range cfg.Policy.Legacy {
		if globMatches(pattern, name) {
			return true
		}
	}
	return false
}

func globMatches(pattern, name string) bool {
	globs, parts := strings.Split(pattern, "/"), strings.Split(name, "/")
	positions := make([]bool, len(parts)+1)
	positions[0] = true
	for _, glob := range globs {
		if glob == "**" {
			for i := 1; i < len(positions); i++ {
				positions[i] = positions[i] || positions[i-1]
			}
			continue
		}
		for i := len(parts); i > 0; i-- {
			match, _ := path.Match(glob, parts[i-1])
			positions[i] = positions[i-1] && match
		}
		positions[0] = false
	}
	return positions[len(parts)]
}
