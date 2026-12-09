package doc

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Kind string

const (
	Rule     Kind = "rule"
	Decision Kind = "decision"
	Question Kind = "question"
)

type Doc struct {
	Path       string   `json:"path"`
	Kind       Kind     `json:"kind"`
	Status     string   `json:"status"`
	Paths      []string `json:"paths,omitempty"`
	VerifiedAt string   `json:"verified_at,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	Body       string   `json:"-"`
	Digest     [32]byte `json:"-"`
	Source     string   `json:"source"`
}

var (
	statuses = map[string][]Kind{
		"active": {Rule, Decision}, "draft": {Rule, Decision}, "archived": {Rule},
		"superseded": {Decision}, "open": {Question}, "resolved": {Question},
	}
	tagPattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	oidPattern = regexp.MustCompile(`^[a-fA-F0-9]{7,40}$`)
)

func ValidStatus(status string) bool { return len(statuses[status]) != 0 }

func (d Doc) Validate() error {
	key, err := d.invalidField()
	if err != nil {
		return fmt.Errorf("%s: %s: %w", d.Path, key, err)
	}
	return nil
}

func (d Doc) invalidField() (string, error) {
	if !slices.Contains(statuses[d.Status], d.Kind) {
		return "status", fmt.Errorf("invalid %s status %q", d.Kind, d.Status)
	}
	if len(d.Paths) == 0 && (d.Kind != Question || d.Paths != nil) {
		return "paths", fmt.Errorf("expected at least one glob")
	}
	for _, pattern := range d.Paths {
		if err := ValidateGlob(pattern); err != nil {
			return "paths", err
		}
	}
	if d.VerifiedAt != "" && !oidPattern.MatchString(d.VerifiedAt) {
		return "verified_at", fmt.Errorf("expected a 7–40 digit hexadecimal commit SHA")
	}
	for _, tag := range d.Tags {
		if !tagPattern.MatchString(tag) {
			return "tags", fmt.Errorf("invalid tag %q", tag)
		}
	}
	if !utf8.ValidString(d.Summary) || strings.ContainsFunc(d.Summary, unicode.IsControl) ||
		strings.ContainsAny(d.Summary, "\u2028\u2029") || utf8.RuneCountInString(d.Summary) > 160 {
		return "summary", fmt.Errorf("expected a single line of at most 160 characters")
	}
	return "", nil
}

func (d Doc) Matches(file string) bool {
	if len(d.Paths) == 0 {
		return d.Kind == Question
	}
	return slices.ContainsFunc(d.Paths, func(pattern string) bool { return Match(pattern, file) })
}

func (kind Kind) Directory() string {
	switch kind {
	case Rule:
		return "rules"
	case Decision:
		return "decisions"
	case Question:
		return "questions"
	}
	return ""
}

// Number identifies numbered filenames. Other names are allowed by the document format.
func (kind Kind) Number(name string) (int, string, bool) {
	if kind == Rule {
		return 0, "", false
	}
	name, md := strings.CutSuffix(path.Base(name), ".md")
	if !md {
		return 0, "", false
	}
	if kind == Question {
		var ok bool
		name, ok = strings.CutPrefix(name, "Q-")
		if !ok {
			return 0, "", false
		}
	}
	id, slug, _ := strings.Cut(name, "-")
	if len(id) != 3 || strings.Trim(id, "0123456789") != "" {
		return 0, "", false
	}
	number, _ := strconv.Atoi(id)
	return number, slug, true
}

const (
	Root           = ".ket"
	MinConfigBytes = 1024
	MaxBytes       = 262144
)

type Config struct {
	MaxBytes    int
	IgnorePaths []string
}

func DefaultConfig() Config {
	return Config{MaxBytes: 16384, IgnorePaths: []string{}}
}
