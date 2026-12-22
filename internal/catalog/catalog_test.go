package catalog_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/josecabralf/dob/internal/catalog"
)

// foldSQL folds one file and describes the catalog, with what is not modelled at the end.
func foldSQL(t *testing.T, sql string) []string {
	t.Helper()
	c := &catalog.Catalog{}
	if err := c.Fold("1.sql", sql); err != nil {
		t.Fatal(err)
	}
	lines := catalogFacts(c)
	for _, u := range c.Unmodelled {
		lines = append(lines, u.String())
	}
	return lines
}

func TestFold(t *testing.T) {
	tests := []struct {
		name, sql string
		want      []string
	}{
		{
			"statements that cannot change a table are ignored",
			`BEGIN; INSERT INTO t SELECT 1; UPDATE t SET a = 1; DELETE FROM t; SELECT 1; WITH x AS (SELECT 1) INSERT INTO t SELECT * FROM x;
			GRANT ALL ON t TO u; REVOKE ALL ON t FROM u; CREATE EXTENSION citext; CREATE SCHEMA IF NOT EXISTS s AUTHORIZATION u;
			SET LOCAL lock_timeout = '1s'; RESET ALL; SAVEPOINT a; RELEASE a; START TRANSACTION; COMMIT; END`,
			nil,
		},
		{
			"everything else is listed by its first words",
			"TRUNCATE t;\n\nALTER TABLE t ADD COLUMN a_rather_long_name text, ADD COLUMN b text;\nROLLBACK;\nDO $$\n" + strings.Repeat("x", 80) + "$$",
			[]string{
				"1.sql:1: TRUNCATE t",
				"1.sql:3: ALTER TABLE t ADD COLUMN a_rather_long_name text, ADD COLUMN ...",
				"1.sql:4: ROLLBACK",
				"1.sql:5: DO ...",
			},
		},
		{
			"objects in CREATE SCHEMA are not lost",
			"CREATE SCHEMA s CREATE TABLE t (a int)",
			[]string{"1.sql:1: CREATE SCHEMA s CREATE TABLE t (a int)"},
		},
		{
			"CREATE OR REPLACE moves the entry",
			"CREATE VIEW s.v AS SELECT 1;\nCREATE FUNCTION f() RETURNS int AS '';\nCREATE OR REPLACE VIEW s.v AS SELECT 2;",
			[]string{"1.sql:2: function f", "1.sql:3: view s.v"},
		},
		{
			"functions that share a name are all listed",
			"CREATE FUNCTION f(int) RETURNS int AS '';\nCREATE FUNCTION f(text) RETURNS int AS '';\nCREATE OR REPLACE FUNCTION f(int) RETURNS int AS '';",
			[]string{"1.sql:1: function f", "1.sql:2: function f", "1.sql:3: function f"},
		},
		{
			"triggers belong to their table",
			"CREATE TABLE t (a int);\nCREATE CONSTRAINT TRIGGER g AFTER UPDATE OF a OR DELETE ON t EXECUTE FUNCTION f();\nCREATE POLICY p ON t;\nCREATE RULE r AS ON INSERT TO t DO NOTHING;\nCREATE TRIGGER g INSTEAD OF INSERT ON v EXECUTE FUNCTION f();",
			[]string{
				"column|public.t|1|a|integer||",
				"1.sql:2: table t: trigger g",
				"1.sql:3: table t: policy p",
				"1.sql:4: table t: rule r",
				"1.sql:5: trigger g on v",
			},
		},
		{
			"a statement on a listed relation is listed",
			"CREATE VIEW v AS SELECT 1;\nCREATE FOREIGN TABLE f (a int) SERVER s;\nSELECT 1 INTO TEMP m;\nCREATE INDEX i ON v (a);\nCREATE INDEX ON f (a);\nCREATE INDEX ON m (a);",
			[]string{
				"1.sql:1: view v", "1.sql:2: foreign table f", "1.sql:3: SELECT 1 INTO TEMP m",
				"1.sql:4: CREATE INDEX i ON v (a)", "1.sql:5: CREATE INDEX ON f (a)", "1.sql:6: CREATE INDEX ON m (a)",
			},
		},
		{
			"a column that cannot be read makes the table known in part",
			"CREATE TABLE t (a int,\n b int WHATEVER ',' (x, y),\n c int, CHECK (c > 0));\nCREATE INDEX i ON t (b);\nCREATE INDEX j ON t (c);",
			[]string{
				"check|public.t|t_c_check|c|",
				"column|public.t|1|a|integer||",
				"column|public.t|2|c|integer||",
				"index|public.t|j|btree||c|",
				"1.sql:2: table t: b int WHATEVER ',' (x, y)",
				"1.sql:4: table t: index i",
			},
		},
		{
			"ALTER TABLE makes the table known in part",
			"CREATE TABLE t (a int);\nALTER TABLE ONLY t ADD COLUMN b int;\nCREATE INDEX i ON t (b);",
			[]string{
				"column|public.t|1|a|integer||",
				"1.sql:2: table t: ADD COLUMN b int",
				"1.sql:3: table t: index i",
			},
		},
		{
			"a constraint that cannot be read leaves the columns known",
			"CREATE TABLE t (a int, UNIQUE (a WITHOUT OVERLAPS))",
			[]string{"column|public.t|1|a|integer||", "1.sql:1: table t: UNIQUE (a WITHOUT OVERLAPS)"},
		},
		{
			"SET NULL with a column list",
			"CREATE TABLE t (a int PRIMARY KEY, b int REFERENCES t ON DELETE SET NULL (b) ON UPDATE NO ACTION)",
			[]string{
				"column|public.t|1|a|integer|not null|",
				"column|public.t|2|b|integer||",
				"foreign key|public.t|t_b_fkey|b|public.t(a) on delete set null",
				"primary key|public.t|t_pkey|a|",
				"1.sql:1: table t: constraint t_b_fkey ON DELETE SET NULL (b)",
			},
		},
		{
			"IF NOT EXISTS keeps the first definition",
			"CREATE TABLE t (a int); CREATE TABLE IF NOT EXISTS t (b int); CREATE INDEX i ON t (a); CREATE INDEX IF NOT EXISTS i ON t (b);",
			[]string{"column|public.t|1|a|integer||", "index|public.t|i|btree||a|"},
		},
		{
			"reserved words are names after a dot",
			"CREATE TABLE auth.user (id int PRIMARY KEY); CREATE TABLE t (a int REFERENCES auth.user)",
			[]string{
				"column|auth.user|1|id|integer|not null|",
				"column|public.t|1|a|integer||",
				"foreign key|public.t|t_a_fkey|a|auth.user(id)",
				"primary key|auth.user|user_pkey|id|",
			},
		},
		{
			"pg_dump clears search_path",
			"SELECT pg_catalog.set_config('search_path', '', false);",
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := foldSQL(t, tt.sql); !slices.Equal(got, tt.want) {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestFoldErrors(t *testing.T) {
	const searchPath = "a change of search_path is not supported, because it decides the schema of every later name"
	tests := []struct{ sql, want string }{
		{"\nCREATE TABLE s.t (\n a int REFERENCES s.u)", "1.sql:2: s.t references s.u, which no earlier migration creates"},
		{"CREATE TABLE t (a int); CREATE TABLE u (a int REFERENCES t)", "1.sql:1: u references t, which has no primary key"},
		{"CREATE TABLE t (a int REFERENCES t (b))", `1.sql:1: column "b" does not exist in t`},
		{"CREATE TABLE t (a int, UNIQUE (b))", `1.sql:1: column "b" does not exist in t`},
		{"CREATE TABLE t (a int);\nCREATE INDEX ON t (b)", `1.sql:2: column "b" does not exist in t`},
		{"CREATE INDEX ON t (b)", "1.sql:1: table t does not exist"},
		{"CREATE TABLE p PARTITION OF t DEFAULT", "1.sql:1: table t does not exist"},
		{"CREATE TABLE t (a int);\nCREATE TABLE t (a int)", "1.sql:2: t already exists"},
		{"CREATE TYPE s.t AS ENUM ('a');\nCREATE DOMAIN s.t AS int", "1.sql:2: s.t already exists"},
		{"SET search_path TO s", "1.sql:1: " + searchPath},
		{"SET LOCAL search_path = s", "1.sql:1: " + searchPath},
		{"SET SCHEMA 's'", "1.sql:1: " + searchPath},
		{"SELECT set_config('search_path', 's', false)", "1.sql:1: " + searchPath},
		{"SELECT 1;\nSELECT 'x", "1.sql:2: this string never closes"},
	}
	for _, tt := range tests {
		c := &catalog.Catalog{}
		if err := c.Fold("1.sql", tt.sql); err == nil || err.Error() != tt.want {
			t.Errorf("%s\ngot  %v\nwant %s", tt.sql, err, tt.want)
		}
	}
}
