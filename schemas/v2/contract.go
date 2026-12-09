package v2

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	baseURL     = "https://ket.invalid/schemas/v2/"
	maxBytes    = 4 << 20
	maxDepth    = 64
	Config      = "config"
	Iteration   = "iteration"
	Bindings    = "repo-bindings"
	ADR         = "adr"
	Contract    = "contract"
	Envelope    = "envelope"
	Declaration = "change-declaration"
	Rules       = "rules"
	Question    = "question"
)

//go:embed *.schema.json
var documents embed.FS

type Contracts struct {
	schemas map[string]*jsonschema.Schema
}

var compiledContracts = sync.OnceValues(compileContracts)

func Compile() (*Contracts, error) {
	return compiledContracts()
}

func compileContracts() (*Contracts, error) {
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(embeddedOnly{})
	names := []string{Config, Iteration, Bindings, Envelope, ADR, Contract, Declaration, Rules, Question}
	for _, name := range append([]string{"common"}, names...) {
		file := name + ".schema.json"
		data, err := documents.ReadFile(file)
		if err != nil {
			return nil, err
		}
		spec, err := decodeObject(data)
		if err != nil {
			return nil, fmt.Errorf("parse schema %s: %w", file, err)
		}
		if err := compiler.AddResource(baseURL+file, spec); err != nil {
			return nil, err
		}
	}
	schemas := make(map[string]*jsonschema.Schema, len(names))
	for _, name := range names {
		schema, err := compiler.Compile(baseURL + name + ".schema.json")
		if err != nil {
			return nil, err
		}
		schemas[name] = schema
	}
	return &Contracts{schemas: schemas}, nil
}

func (c *Contracts) Validate(name string, data []byte) error {
	schema, ok := c.schemas[name]
	if !ok {
		return fmt.Errorf("unknown schema %q", name)
	}
	value, err := decodeObject(data)
	if err != nil {
		return err
	}
	return schema.Validate(value)
}

type embeddedOnly struct{}

func (embeddedOnly) Load(url string) (any, error) {
	return nil, fmt.Errorf("schema resource %q is not bundled", url)
}

type ParseError struct {
	Location string
	Err      error
}

func (e *ParseError) Error() string { return fmt.Sprintf("invalid JSON at %q: %v", e.Location, e.Err) }
func (e *ParseError) Unwrap() error { return e.Err }

func decodeObject(data []byte) (map[string]any, error) {
	if len(data) > maxBytes {
		return nil, &ParseError{Err: errors.New("byte limit exceeded")}
	}
	if !utf8.Valid(data) {
		return nil, &ParseError{Err: errors.New("expected UTF-8")}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	value, err := readValue(decoder, "", 0)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, &ParseError{Err: errors.New("trailing data after top-level object")}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, &ParseError{Err: errors.New("expected one top-level object")}
	}
	return object, nil
}

func readValue(decoder *json.Decoder, location string, depth int) (any, error) {
	if depth > maxDepth {
		return nil, &ParseError{Location: location, Err: errors.New("nesting limit exceeded")}
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, &ParseError{Location: location, Err: err}
	}
	switch token {
	case json.Delim('{'):
		values := map[string]any{}
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return nil, &ParseError{Location: location, Err: err}
			}
			field := key.(string)
			child := location + "/" + pointerEscape.Replace(field)
			if _, duplicate := values[field]; duplicate {
				return nil, &ParseError{Location: child, Err: errors.New("duplicate object key")}
			}
			value, err := readValue(decoder, child, depth+1)
			if err != nil {
				return nil, err
			}
			values[field] = value
		}
		return values, readEnd(decoder, location)
	case json.Delim('['):
		values := []any{}
		for decoder.More() {
			child := location + "/" + strconv.Itoa(len(values))
			value, err := readValue(decoder, child, depth+1)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, readEnd(decoder, location)
	default:
		return token, nil
	}
}

var pointerEscape = strings.NewReplacer("~", "~0", "/", "~1")

func readEnd(decoder *json.Decoder, location string) error {
	if _, err := decoder.Token(); err != nil {
		return &ParseError{Location: location, Err: err}
	}
	return nil
}
