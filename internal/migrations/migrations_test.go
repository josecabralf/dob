package migrations

import (
	"strings"
	"testing"

	"github.com/josecabralf/dob/internal/testutil"
)

func TestReadDirs(t *testing.T) {
	root := testutil.WriteFiles(t, map[string]string{
		"a/9_x.sql":                    "CREATE TABLE a9 (id int);",
		"a/10_x.up.sql":                "CREATE TABLE a10 (id int);",
		"a/10_x.down.sql":              "DROP TABLE a10;",
		"a/00011_backfill.go":          "package migrations",
		"a/00011_backfill_test.go":     "package migrations",
		"a/20240102030405000000_x.sql": "CREATE TABLE a2024 (id int);",
		"a/repeatable.sql":             "CREATE TABLE a_last (id int);",
		"a/helpers.go":                 "package migrations",
		"a/12_sub/1.sql":               "CREATE TABLE sub (id int);",
		"b/1.sql":                      "CREATE TABLE b1 (id int);",
	})
	t.Chdir(root)
	c, dirs, err := ReadDirs([]string{"b/", "a"})
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for _, table := range c.Tables {
		tables = append(tables, table.Name)
	}
	if got, want := strings.Join(tables, " "), "b1 a9 a10 a2024 a_last"; got != want {
		t.Errorf("got tables %s, want %s", got, want)
	}
	if len(c.Unmodelled) != 1 || c.Unmodelled[0].String() != "a/00011_backfill.go: Go migration" {
		t.Errorf("got %v, want only the Go migration", c.Unmodelled)
	}
	if dirs[0].Path != "b" || len(dirs[1].Files) != 4 {
		t.Errorf("got %v", dirs)
	}
}

func TestReadDirsEmpty(t *testing.T) {
	t.Chdir(testutil.WriteFiles(t, map[string]string{"a/README": ""}))
	if _, _, err := ReadDirs([]string{"a"}); err == nil || err.Error() != "a has no migration files" {
		t.Errorf("got error %v", err)
	}
}

func TestRollbackIsSkipped(t *testing.T) {
	const up, down = "CREATE TABLE t (a int);\n", "CREATE TABLE down (a int);\n"
	for name, sql := range map[string]string{
		"goose":                   "-- +goose Up\n" + up + "-- +goose Down\n" + down,
		"goose without a space":   "--+goose Up\n" + up + "--+goose Down\n" + down,
		"dbmate without a space":  "--migrate:up\n" + up + "--migrate:down\n" + down,
		"goose with odd spacing":  "--  +goose  up\r\n" + up + "--  +goose  DOWN\r\n" + down,
		"sql-migrate":             "-- +migrate Up\n" + up + "-- +migrate Down notransaction\n" + down,
		"sql-migrate, down first": "-- +migrate Down\n" + down + "-- +migrate Up\n" + up,
		"dbmate":                  "-- migrate:up\n" + up + "-- migrate:down transaction:false\n" + down,
		"tern":                    up + "---- create above / drop below ----\n" + down,
		"byte order mark":         "\ufeff" + up,
	} {
		c, _, err := ReadDirs([]string{testutil.WriteFiles(t, map[string]string{"1.sql": sql})})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(c.Tables) != 1 || c.Tables[0].Name != "t" {
			t.Errorf("%s: got tables %v", name, c.Tables)
		}
	}
}
