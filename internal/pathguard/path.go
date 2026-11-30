package pathguard

import (
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"
)

func Valid(name string) bool {
	if !utf8.ValidString(name) || !fs.ValidPath(name) || strings.ContainsAny(name, "\\\x00") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func OpenRoot(name string) (*os.File, error) {
	root, err := os.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("open root directory: %w", err)
	}
	return dir, nil
}
