// Package scaffold generates a neutral, editable schema-1 template starter.
package scaffold

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

//go:embed all:starter
var starter embed.FS

func Files(name string) (map[string][]byte, error) {
	if !regexp.MustCompile(`^[a-z][a-z0-9_-]*$`).MatchString(name) {
		return nil, fmt.Errorf("name must start with a lowercase letter and contain only lowercase letters, digits, underscores or hyphens")
	}
	files := map[string][]byte{}
	err := fs.WalkDir(starter, "starter", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := starter.ReadFile(path)
		if err != nil {
			return err
		}
		files[strings.TrimPrefix(path, "starter/")] = []byte(strings.ReplaceAll(string(body), "PMTOOL_TEMPLATE_NAME", name))
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// Generate accepts a new destination only. Existing files, directories and
// symlinks are never replaced, even when they contain identical starter content.
func Generate(destination string, files map[string][]byte) ([]string, error) {
	root, err := filepath.Abs(destination)
	if err != nil {
		return nil, err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(root))
	if err != nil {
		return nil, err
	}
	if parent != filepath.Dir(root) {
		return nil, fmt.Errorf("output parent must not contain symlinks")
	}
	var names []string
	for name := range files {
		if name == "" || filepath.IsAbs(name) || strings.ContainsAny(name, "\\\x00\r\n") {
			return nil, fmt.Errorf("unsafe starter path")
		}
		for part := range strings.SplitSeq(name, "/") {
			if part == "" || part == "." || part == ".." || part == ".git" {
				return nil, fmt.Errorf("unsafe starter path")
			}
		}
		names = append(names, name)
	}
	sort.Strings(names)
	if err := os.Mkdir(root, 0700); err != nil {
		return nil, fmt.Errorf("template output must be a new directory: %w", err)
	}
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		if err := writeNew(path, files[name]); err != nil {
			return nil, fmt.Errorf("starter is incomplete at %s: %w", root, err)
		}
	}
	return names, nil
}

func writeNew(path string, body []byte) (caught error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600) // #nosec G304 -- Caller-selected new template directory; validated relative paths and exclusive creation.
	if err != nil {
		return err
	}
	defer func() {
		if err := file.Close(); caught == nil {
			caught = err
		}
	}()
	_, err = file.Write(body)
	return err
}
