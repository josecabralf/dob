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

type Dir struct {
	Path  string
	Files []string
}

// Goose and dbmate accept a marker without the space after the dashes, sql-migrate does not.
var (
	upMarker   = regexp.MustCompile(`^(-- ?\+goose up|-- \+migrate up|-- ?migrate:up)`)
	downMarker = regexp.MustCompile(`^(-- ?\+goose down|-- \+migrate down|-- ?migrate:down|---- create above / drop below ----)`)
)

var goMigration = regexp.MustCompile(`^[0-9]+_.*\.go$`)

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
		if err := c.Fold(file, BlankRollback(string(src))); err != nil {
			return Dir{}, err
		}
		dir.Files = append(dir.Files, name)
	}
	return dir, nil
}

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

func compareVersions(a, b string) int {
	version := func(name string) string { return name[:len(name)-len(strings.TrimLeft(name, "0123456789"))] }
	va, vb := version(a), version(b)
	if (va == "") != (vb == "") {
		return cmp.Compare(len(vb), len(va))
	}
	va, vb = strings.TrimLeft(va, "0"), strings.TrimLeft(vb, "0")
	return cmp.Or(cmp.Compare(len(va), len(vb)), cmp.Compare(va, vb), cmp.Compare(a, b))
}

func BlankRollback(src string) string {
	lines := strings.Split(strings.TrimPrefix(src, "\ufeff"), "\n")
	down := false
	for i, line := range lines {
		line = strings.ToLower(strings.Join(strings.Fields(line), " "))
		switch {
		case downMarker.MatchString(line):
			down = true
		case upMarker.MatchString(line):
			down = false
		}
		if down {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}
