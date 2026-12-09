package doc

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type fieldType int

const (
	scalar fieldType = iota
	list
)

type field struct {
	line   int
	value  string
	values []string
}

var docFields = map[string]fieldType{
	"status": scalar, "paths": list, "verified_at": scalar, "tags": list, "summary": scalar,
}

func Parse(name string, kind Kind, data string, source string) (Doc, error) {
	first, rest, found := strings.Cut(data, "\n")
	if !found || strings.TrimSuffix(first, "\r") != "---" {
		return Doc{}, fmt.Errorf("%s:1: expected opening ---", name)
	}
	offset := len(first) + 1
	closeLine := 2
	for line := range strings.SplitSeq(rest, "\n") {
		if strings.TrimSuffix(line, "\r") == "---" {
			fields, err := parseFields(name, data[:offset], docFields)
			if err != nil {
				return Doc{}, err
			}
			body := data[min(offset+len(line)+1, len(data)):]
			if !utf8.ValidString(body) {
				return Doc{}, fmt.Errorf("%s:%d: invalid UTF-8", name, closeLine+1)
			}
			if sha, present := fields["verified_at"]; present && sha.value == "" {
				return Doc{}, fmt.Errorf("%s:%d: verified_at: expected a commit SHA", name, sha.line)
			}
			d := Doc{
				Path: name, Kind: kind, Status: fields["status"].value, Paths: fields["paths"].values,
				VerifiedAt: fields["verified_at"].value, Tags: fields["tags"].values, Summary: fields["summary"].value,
				Body: body, Source: source,
			}
			if key, err := d.invalidField(); err != nil {
				return Doc{}, fmt.Errorf("%s:%d: %s: %w", name, max(fields[key].line, 1), key, err)
			}
			return d, nil
		}
		closeLine++
		offset += len(line) + 1
	}
	return Doc{}, fmt.Errorf("%s:1: missing closing ---", name)
}

func parseFields(name, contents string, allowed map[string]fieldType) (map[string]field, error) {
	fields := map[string]field{}
	if !utf8.ValidString(contents) {
		return nil, fmt.Errorf("%s:1: invalid UTF-8", name)
	}
	decoder := yaml.NewDecoder(strings.NewReader(contents))
	var document, extra yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return fields, nil
		}
		return nil, yamlError(name, err)
	}
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, yamlError(name, err)
		}
		return nil, fmt.Errorf("%s:%d: expected a single YAML document", name, extra.Line)
	}

	root := document.Content[0]
	if emptyScalar(root) {
		return fields, nil
	}
	if !simpleNode(root, yaml.MappingNode) {
		return nil, fmt.Errorf("%s:%d: expected a mapping of fields", name, root.Line)
	}
	lines := strings.Split(contents, "\n")
	for i := 0; i < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		kind, known := allowed[key.Value]
		if !simpleNode(key, yaml.ScalarNode) || key.ShortTag() != "!!str" || !known {
			return nil, fmt.Errorf("%s:%d: unknown field or invalid key %q", name, key.Line, key.Value)
		}
		if _, exists := fields[key.Value]; exists {
			return nil, fmt.Errorf("%s:%d: duplicate field %q", name, key.Line, key.Value)
		}
		entry := field{line: key.Line}
		if kind == scalar {
			if err := validateScalar(name, key.Value, value, lines); err != nil {
				return nil, err
			}
			entry.value = value.Value
		} else {
			if !simpleNode(value, yaml.SequenceNode) && !emptyScalar(value) {
				return nil, fmt.Errorf("%s:%d: %s: expected a string list", name, value.Line, key.Value)
			}
			entry.values = make([]string, 0, len(value.Content))
			source := lines
			if value.Style&yaml.FlowStyle != 0 {
				source = nil
			}
			for _, item := range value.Content {
				if err := validateScalar(name, key.Value, item, source); err != nil {
					return nil, err
				}
				entry.values = append(entry.values, item.Value)
			}
		}
		fields[key.Value] = entry
	}
	return fields, nil
}

func simpleNode(node *yaml.Node, kind yaml.Kind) bool {
	unsupported := yaml.TaggedStyle | yaml.LiteralStyle | yaml.FoldedStyle
	return node.Kind == kind && node.Anchor == "" && node.Style&unsupported == 0
}

func emptyScalar(node *yaml.Node) bool {
	return simpleNode(node, yaml.ScalarNode) && node.ShortTag() == "!!null" && node.Value == ""
}

func validateScalar(name, key string, node *yaml.Node, lines []string) error {
	if !simpleNode(node, yaml.ScalarNode) || emptyScalar(node) {
		return fmt.Errorf("%s:%d: %s: expected a simple scalar", name, node.Line, key)
	}
	if node.Style != 0 || len(lines) == 0 || !strings.ContainsAny(node.Value, " \n") {
		return nil
	}
	// YAML folds a misindented list item into the preceding plain scalar.
	if node.Line >= 1 && node.Line <= len(lines) {
		line := []rune(lines[node.Line-1])
		column := node.Column - 1
		if column >= 0 && column <= len(line) && strings.HasPrefix(string(line[column:]), node.Value) {
			return nil
		}
	}
	return fmt.Errorf("%s:%d: invalid indentation or multiline scalar in %s", name, node.Line+1, key)
}

func yamlError(name string, err error) error {
	if detail, ok := strings.CutPrefix(err.Error(), "yaml: line "); ok {
		return fmt.Errorf("%s:%s", name, detail)
	}
	return fmt.Errorf("%s:1: %w", name, err)
}

func Render(d Doc) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "---\nstatus: %s\n", d.Status)
	writeList := func(key string, entries []string) {
		if len(entries) == 0 {
			return
		}
		fmt.Fprintf(&b, "%s:\n", key)
		for _, entry := range entries {
			fmt.Fprintf(&b, "  - %s\n", strconv.Quote(entry))
		}
	}
	writeList("paths", d.Paths)
	if d.VerifiedAt != "" {
		fmt.Fprintf(&b, "verified_at: %s\n", d.VerifiedAt)
	}
	writeList("tags", d.Tags)
	if d.Summary != "" {
		fmt.Fprintf(&b, "summary: %s\n", strconv.Quote(d.Summary))
	}
	b.WriteString("---\n")
	b.WriteString(d.Body)
	return []byte(b.String())
}

var configFields = map[string]fieldType{"default_max_bytes": scalar, "ignore_paths": list}

func ParseConfig(name, data string) (Config, error) {
	fields, err := parseFields(name, data, configFields)
	if err != nil {
		return Config{}, err
	}
	config := DefaultConfig()
	if setting, ok := fields["default_max_bytes"]; ok {
		config.MaxBytes, err = strconv.Atoi(setting.value)
		if err != nil || config.MaxBytes < MinConfigBytes || config.MaxBytes > MaxBytes {
			return Config{}, fmt.Errorf(
				"%s:%d: default_max_bytes must be in %d..%d",
				name,
				setting.line,
				MinConfigBytes,
				MaxBytes,
			)
		}
	}
	if setting, ok := fields["ignore_paths"]; ok {
		for _, pattern := range setting.values {
			if err := ValidateGlob(pattern); err != nil {
				return Config{}, fmt.Errorf("%s:%d: ignore_paths: %w", name, setting.line, err)
			}
		}
		config.IgnorePaths = setting.values
	}
	return config, nil
}
