// Package migrations finds the migration files and applies them to a catalog.
package migrations

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/catalog"
)

// Dir is a migration directory with the names of the SQL files read from it.
type Dir struct {
	Path  string
	Files []string
}

// sections holds the comments that start the forward and the rollback part of a migration.
var sections = []struct{ up, down string }{
	{"-- +goose up", "-- +goose down"},
	{"-- +migrate up", "-- +migrate down"},
	{"-- migrate:up", "-- migrate:down"},
	{"---- create above / drop below ----", "---- create above / drop below ----"},
}

var goMigration = regexp.MustCompile(`^[0-9]+_.*\.go$`)

// ReadDirs applies the migrations in dirs to an empty catalog, one directory after the other.
func ReadDirs(paths []string) (*catalog.Catalog, []Dir, error) {
	c := &catalog.Catalog{}
	var dirs []Dir
	for _, path := range paths {
		dir, err := readDir(c, path)
		if err != nil {
			return nil, nil, err
		}
		dirs = append(dirs, dir)
	}
	return c, dirs, nil
}

func readDir(c *catalog.Catalog, path string) (Dir, error) {
	names, err := Files(path)
	if err != nil {
		return Dir{}, err
	}
	if len(names) == 0 {
		return Dir{}, fmt.Errorf("%s has no migration files", path)
	}
	dir := Dir{Path: filepath.Clean(path)}
	for _, name := range names {
		file := filepath.Join(path, name)
		if goMigration.MatchString(name) {
			c.Unmodelled = append(c.Unmodelled, catalog.Unmodelled{Object: "Go migration", File: file})
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			return Dir{}, err
		}
		if err := c.Fold(file, ForwardPart(string(src))); err != nil {
			return Dir{}, err
		}
		dir.Files = append(dir.Files, name)
	}
	return dir, nil
}

// Files returns the names of the migrations in a directory, in the order to apply them.
func Files(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case entry.IsDir(), strings.HasSuffix(name, ".down.sql"), strings.HasSuffix(name, "_test.go"):
		case strings.HasSuffix(name, ".sql"), goMigration.MatchString(name):
			names = append(names, name)
		}
	}
	slices.SortStableFunc(names, compareVersions)
	return names, nil
}

// compareVersions orders file names by leading number, then by name. Names without a number come last.
func compareVersions(a, b string) int {
	version := func(name string) string { return name[:len(name)-len(strings.TrimLeft(name, "0123456789"))] }
	va, vb := version(a), version(b)
	if (va == "") != (vb == "") {
		return cmp.Compare(len(vb), len(va))
	}
	va, vb = strings.TrimLeft(va, "0"), strings.TrimLeft(vb, "0")
	return cmp.Or(cmp.Compare(len(va), len(vb)), cmp.Compare(va, vb), cmp.Compare(a, b))
}

// ForwardPart blanks the rollback part and keeps the line numbers.
func ForwardPart(src string) string {
	lines := strings.Split(strings.TrimPrefix(src, "\ufeff"), "\n")
	down := false
	for i, line := range lines {
		// The tools accept any case and spacing in these comments.
		line = strings.ToLower(strings.Join(strings.Fields(line), " "))
		for _, s := range sections {
			switch {
			case strings.HasPrefix(line, s.down):
				down = true
			case strings.HasPrefix(line, s.up):
				down = false
			}
		}
		if down {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}
