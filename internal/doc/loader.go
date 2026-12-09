package doc

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"ket/internal/snapshot"
)

const maxKnowledgeBytes = 32 << 20

type Library struct {
	Config Config
	Docs   []Doc
	Errors []string
}

func Load(ctx context.Context, reader snapshot.SnapshotReader) (Library, error) {
	library := Library{Config: DefaultConfig(), Docs: []Doc{}, Errors: []string{}}
	const configName = Root + "/config.yaml"
	config, err := reader.ReadFile(ctx, "config.yaml")
	switch {
	case err == nil:
		library.Config, err = ParseConfig(configName, string(config.Bytes))
		if err != nil {
			library.Errors = append(library.Errors, err.Error())
		}
	case errors.Is(err, snapshot.ErrNotFile):
		library.Errors = append(library.Errors, configName+": expected a regular file")
	case !errors.Is(err, fs.ErrNotExist):
		return library, fmt.Errorf("%s: %w", configName, err)
	}

	total := len(config.Bytes)
	for _, kind := range []Kind{Rule, Decision, Question} {
		dir := kind.Directory()
		if _, err := reader.Stat(ctx, dir); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return library, err
		}
		numbers := map[int]string{}
		err := reader.Walk(ctx, dir, func(entry snapshot.Entry) error {
			name := path.Join(Root, entry.Path)
			if entry.Kind == snapshot.Directory {
				return nil
			}
			if entry.Kind != snapshot.File {
				library.Errors = append(library.Errors, name+": expected a regular file or directory")
				return nil
			}
			if entry.Path == dir {
				library.Errors = append(library.Errors, name+": expected a directory")
				return nil
			}
			if path.Ext(entry.Path) != ".md" {
				return nil
			}
			depth := 1
			if kind == Rule {
				depth++
			}
			if strings.Count(entry.Path, "/") > depth {
				library.Errors = append(library.Errors, name+": document is nested too deeply")
				return nil
			}
			if number, _, ok := kind.Number(entry.Path); ok {
				if first, exists := numbers[number]; exists {
					library.Errors = append(library.Errors, fmt.Sprintf("%s: duplicate number also used by %s", name, first))
				} else {
					numbers[number] = name
				}
			}
			content, err := reader.ReadFile(ctx, entry.Path)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			total += len(content.Bytes)
			if total > maxKnowledgeBytes {
				return fmt.Errorf("%s: %w", name, snapshot.ErrLimit)
			}
			d, err := Parse(name, kind, string(content.Bytes), reader.Identity().Source)
			if err != nil {
				library.Errors = append(library.Errors, err.Error())
			} else {
				d.Digest = content.SHA256
				library.Docs = append(library.Docs, d)
			}
			return nil
		})
		if err != nil {
			return library, err
		}
	}
	return library, nil
}
