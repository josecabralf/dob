// Package config reads dob.yaml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/migrations"
	"go.yaml.in/yaml/v3"
)

// Config is the content of dob.yaml.
type Config struct {
	Migrations []string
	Out        string            // "" for stdout
	Types      map[string]string // descriptions by name
	Relations  map[string]string // referenced columns by referencing column
}

// Read changes the working directory to that of the config file, because every path in the
// file, the output, and the messages is relative to it.
func Read(path string) (Config, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	cfg, err := parse(src)
	if err == nil {
		err = os.Chdir(filepath.Dir(path))
	}
	if err == nil {
		cfg.Migrations, err = expand(cfg.Migrations)
	}
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func parse(src []byte) (Config, error) {
	var cfg Config
	decoder := yaml.NewDecoder(bytes.NewReader(src))
	decoder.KnownFields(true)
	err := decoder.Decode(&cfg)
	var invalid *yaml.TypeError
	if errors.As(err, &invalid) {
		return cfg, errors.New(unknownKey.ReplaceAllString(strings.Join(invalid.Errors, "; "), "dob has no key $1"))
	}
	// The decoder returns io.EOF for a file without a document.
	if err != nil && err != io.EOF {
		return cfg, err
	}
	switch err := decoder.Decode(new(yaml.Node)); {
	case err == nil:
		return cfg, errors.New("more than one YAML document")
	case err != io.EOF:
		return cfg, err
	case len(cfg.Migrations) == 0:
		return cfg, errors.New("migrations has no entries")
	}
	return cfg, nil
}

var unknownKey = regexp.MustCompile(`field (\S+) not found in type config\.Config`)

// expand returns the directories that the entries of migrations match, each one once.
func expand(entries []string) ([]string, error) {
	var dirs []string
	var seen []os.FileInfo
	for _, entry := range entries {
		if entry == "" {
			return nil, errors.New("migrations has an empty entry")
		}
		if strings.Contains(entry, "**") {
			return nil, fmt.Errorf("migrations: %s: ** is not supported, use one * for each directory level", entry)
		}
		matches, err := filepath.Glob(filepath.Clean(entry))
		if err != nil {
			return nil, fmt.Errorf("migrations: %s: %w", entry, err)
		}
		found := false
		for _, path := range matches {
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			if !info.IsDir() {
				continue
			}
			files, err := migrations.Files(path)
			if err != nil {
				return nil, err
			}
			if len(files) == 0 {
				continue
			}
			found = true
			if !slices.ContainsFunc(seen, func(other os.FileInfo) bool { return os.SameFile(info, other) }) {
				seen = append(seen, info)
				dirs = append(dirs, path)
			}
		}
		if !found {
			return nil, fmt.Errorf("migrations: %s matches no directory with migration files", entry)
		}
	}
	return dirs, nil
}
