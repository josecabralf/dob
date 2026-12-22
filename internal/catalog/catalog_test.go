package catalog_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/josecabralf/dob/internal/catalog"
	"github.com/josecabralf/dob/internal/lexer"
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
			"TRUNCATE t;\n\nALTER VIEW v ALTER COLUMN a_rather_long_name SET DEFAULT concat('x', 'y', 'z');\nROLLBACK;\nDO $$\n" + strings.Repeat("x", 80) + "$$",
			[]string{
				"1.sql:1: TRUNCATE t",
				"1.sql:3: ALTER VIEW v ALTER COLUMN a_rather_long_name SET DEFAULT ...",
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
			"only an added column that cannot be read makes the table known in part",
			"CREATE TABLE t (a int);\nALTER TABLE t CLUSTER ON x, ADD COLUMN b int WHATEVER,\n ADD c int;\nCREATE INDEX i ON t (b);",
			[]string{
				"column|public.t|1|a|integer||",
				"column|public.t|2|c|integer||",
				"1.sql:2: table t: CLUSTER ON x",
				"1.sql:2: table t: ADD COLUMN b int WHATEVER",
				"1.sql:4: table t: index i",
			},
		},
		{
			"a table known in part can have the missing column",
			`CREATE TABLE u (a int);
CREATE TABLE t (LIKE u, b int);
ALTER TABLE t DROP COLUMN a;
ALTER TABLE t DROP COLUMN IF EXISTS a;
ALTER TABLE t RENAME COLUMN a TO c;
ALTER TABLE t ALTER COLUMN a SET NOT NULL, ALTER b SET NOT NULL;
ALTER TABLE t ADD COLUMN IF NOT EXISTS a text UNIQUE;
ALTER TABLE t ADD CONSTRAINT t_key UNIQUE (a, b), ADD CHECK (a > 0);
ALTER TABLE t DROP CONSTRAINT IF EXISTS nope, DROP CONSTRAINT t_key;
ALTER TABLE t RENAME CONSTRAINT nope TO yep;
ALTER TABLE t ADD PRIMARY KEY USING INDEX nope;
ALTER TABLE u ADD COLUMN t int REFERENCES t (a);`,
			[]string{
				"check|public.t|t_check||",
				"column|public.t|1|b|integer|not null|",
				"column|public.u|1|a|integer||",
				"column|public.u|2|t|integer||",
				"1.sql:2: table t: LIKE u",
				"1.sql:3: table t: DROP COLUMN a",
				"1.sql:4: table t: DROP COLUMN IF EXISTS a",
				"1.sql:5: table t: RENAME COLUMN a TO c",
				"1.sql:6: table t: ALTER COLUMN a SET NOT NULL",
				"1.sql:7: table t: ADD COLUMN IF NOT EXISTS a text UNIQUE",
				"1.sql:9: table t: DROP CONSTRAINT IF EXISTS nope",
				"1.sql:10: table t: RENAME CONSTRAINT nope TO yep",
				"1.sql:11: table t: PRIMARY KEY USING INDEX nope",
				"1.sql:12: table u: column t REFERENCES t (a)",
			},
		},
		{
			"a table that inherits can get columns from its parent",
			"CREATE TABLE t (a int);\nALTER TABLE t INHERIT u;\nALTER TABLE t ALTER b SET NOT NULL;",
			[]string{
				"column|public.t|1|a|integer||",
				"1.sql:2: table t: INHERIT u",
				"1.sql:3: table t: ALTER b SET NOT NULL",
			},
		},
		{
			"entries follow the names of what they belong to",
			`CREATE TABLE t (a int COLLATE "C" CONSTRAINT k UNIQUE DEFERRABLE, b int COLLATE "C");
ALTER TABLE t RENAME a TO "A"; ALTER TABLE t RENAME CONSTRAINT k TO "K"; ALTER TABLE t DROP b; ALTER TABLE t RENAME TO u;`,
			[]string{
				"column|public.u|1|A|integer||",
				"unique|public.u|K|A|",
				`1.sql:1: table u: column "A" COLLATE "C"`,
				`1.sql:1: table u: constraint "K" deferrable`,
			},
		},
		{
			"with two equal keys, CASCADE does not say if a foreign key is gone",
			"CREATE TABLE t (a int UNIQUE);\nCREATE UNIQUE INDEX i ON t (a);\nCREATE TABLE u (a int REFERENCES t (a));\nALTER TABLE t DROP CONSTRAINT t_a_key CASCADE;",
			[]string{
				"column|public.t|1|a|integer||",
				"column|public.u|1|a|integer||",
				"foreign key|public.u|u_a_fkey|a|public.t(a)",
				"index|public.t|i|btree|unique|a|",
				"1.sql:4: table t: DROP CONSTRAINT t_a_key CASCADE",
			},
		},
		{
			"a type that no migration creates can still change",
			"ALTER TYPE citext RENAME TO text2;\nALTER DOMAIN d DROP NOT NULL;",
			[]string{"1.sql:1: ALTER TYPE citext RENAME TO text2", "1.sql:2: ALTER DOMAIN d DROP NOT NULL"},
		},
		{
			"an index of a table known in part can be renamed",
			"CREATE TABLE u (a int);\nCREATE TABLE t (LIKE u INCLUDING ALL);\nALTER INDEX t_a_idx RENAME TO i;",
			[]string{"column|public.u|1|a|integer||", "1.sql:2: table t: LIKE u INCLUDING ALL", "1.sql:3: ALTER INDEX t_a_idx RENAME TO i"},
		},
		{
			"an expression can have the old name of something else than a column",
			`CREATE TYPE s.mood AS ENUM ('ok', 'very bad'); CREATE SEQUENCE seq;
CREATE TABLE t (s int DEFAULT nextval('s.other'), mood text, CHECK (mood <> 'ok'), CHECK (mood::s.mood <> 'very bad'), n int DEFAULT nextval('seq'));
ALTER TYPE s.mood RENAME TO feeling;
ALTER TYPE s.feeling RENAME VALUE 'very bad' TO 'bad';
ALTER TYPE s.feeling RENAME VALUE 'ok' TO 'fine';
ALTER SEQUENCE seq RENAME TO seq2;
ALTER SCHEMA s RENAME TO s2;`,
			[]string{
				"check|public.t|t_mood_check1|mood|",
				"check|public.t|t_mood_check|mood|",
				"column|public.t|1|s|integer||default",
				"column|public.t|2|mood|text||",
				"column|public.t|3|n|integer||default",
				"enum|s2.feeling|fine,bad",
				"1.sql:1: sequence seq2",
				"1.sql:3: enum s2.feeling: RENAME TO feeling",
				"1.sql:4: enum s2.feeling: RENAME VALUE 'very bad' TO 'bad'",
				"1.sql:5: enum s2.feeling: RENAME VALUE 'ok' TO 'fine'",
				"1.sql:6: ALTER SEQUENCE seq RENAME TO seq2",
				"1.sql:7: ALTER SCHEMA s RENAME TO s2",
			},
		},
		{
			"DROP removes a temporary table, but only if no other table has its name",
			"CREATE TEMP TABLE a (x int);\nCREATE INDEX i ON a (x);\nCREATE TABLE b (y int);\nCREATE TEMP TABLE b (x int);\nDROP TABLE a;\nDROP TABLE b;",
			[]string{"column|public.b|1|y|integer||", "1.sql:4: temporary table b", "1.sql:6: DROP TABLE b"},
		},
		{
			"COMMENT ON other objects",
			"CREATE VIEW v AS SELECT 1; CREATE TYPE r AS RANGE (subtype = int4); CREATE TABLE p (LIKE v);\n" +
				"COMMENT ON VIEW v IS 'x'; COMMENT ON COLUMN v.a IS 'x'; COMMENT ON TYPE r IS 'x';\n" +
				"COMMENT ON COLUMN p.b IS 'x';\nCOMMENT ON INDEX i IS 'x';\nCOMMENT ON TYPE citext IS NULL;",
			[]string{
				"1.sql:1: view v", "1.sql:1: type r", "1.sql:1: table p: LIKE v",
				"1.sql:3: COMMENT ON COLUMN p.b IS 'x'", "1.sql:4: COMMENT ON INDEX i IS 'x'", "1.sql:5: COMMENT ON TYPE citext IS NULL",
			},
		},
		{
			"something can be gone without an entry",
			"DROP VIEW v;\nDROP TYPE citext;\nDROP FUNCTION f(int);\nDROP TRIGGER g ON t;\nDROP EXTENSION citext;\nDROP TYPE IF EXISTS citext; DROP VIEW IF EXISTS v; DROP TRIGGER IF EXISTS g ON t; DROP FUNCTION IF EXISTS f;",
			[]string{
				"1.sql:1: DROP VIEW v", "1.sql:2: DROP TYPE citext", "1.sql:3: DROP FUNCTION f(int)",
				"1.sql:4: DROP TRIGGER g ON t", "1.sql:5: DROP EXTENSION citext",
			},
		},
		{
			"CASCADE drops the columns of a type that no migration creates",
			"CREATE TABLE t (a citext, b int);\nDROP TYPE citext CASCADE;",
			[]string{"column|public.t|1|b|integer||", "1.sql:2: DROP TYPE citext CASCADE"},
		},
		{
			"CASCADE can change a default or drop a check",
			"CREATE TYPE mood AS ENUM ('ok');\nCREATE TABLE t (a text DEFAULT 'ok'::mood);\nDROP TYPE mood CASCADE;\nCREATE SEQUENCE q;\nCREATE TABLE u (a int DEFAULT nextval('q'));\nDROP SEQUENCE q CASCADE;",
			[]string{
				"column|public.t|1|a|text||default",
				"column|public.u|1|a|integer||default",
				"1.sql:3: DROP TYPE mood CASCADE",
				"1.sql:6: DROP SEQUENCE q CASCADE",
			},
		},
		{
			"nothing tells whether a listed relation still exists",
			"CREATE VIEW v AS SELECT 1;\nCREATE TABLE IF NOT EXISTS v (a int);",
			[]string{"1.sql:1: view v", "1.sql:2: CREATE TABLE IF NOT EXISTS v (a int)"},
		},
		{
			"a new table replaces a listed relation",
			"CREATE VIEW v AS SELECT 1;\nDO 'drop it';\nCREATE TABLE v (a int);",
			[]string{"column|public.v|1|a|integer||", "1.sql:2: DO 'drop it'"},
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
			"a change of owner is ignored, also for an object that is not known",
			`ALTER TABLE t_id_seq OWNER TO u; ALTER VIEW v OWNER TO CURRENT_USER; ALTER SCHEMA s OWNER TO "U"; ALTER TYPE e OWNER TO u;
ALTER FUNCTION f(int, text) OWNER TO u; ALTER OPERATOR FAMILY o USING btree OWNER TO u; ALTER LARGE OBJECT 1 OWNER TO u;
CREATE TABLE t (owner int, a int) PARTITION BY LIST (a); CREATE TABLE t_1 PARTITION OF t DEFAULT;
ALTER TABLE t ADD b int, OWNER TO u;
ALTER TABLE t_1 OWNER TO u, CLUSTER ON i;
ALTER TABLE t RENAME owner TO c;`,
			[]string{
				"column|public.t_1|1|c|integer||", "column|public.t_1|2|a|integer||", "column|public.t_1|3|b|integer||",
				"column|public.t|1|c|integer||", "column|public.t|2|a|integer||", "column|public.t|3|b|integer||",
				"1.sql:5: table t_1: CLUSTER ON i",
			},
		},
		{
			"VALIDATE CONSTRAINT removes only the entry that it makes outdated",
			`CREATE TABLE t (a int);
ALTER TABLE t ADD CONSTRAINT c CHECK (a > 0) NO INHERIT NOT VALID, ADD CONSTRAINT d CHECK (a > 1) NOT VALID;
ALTER TABLE t VALIDATE CONSTRAINT c;
CREATE DOMAIN n AS int;
ALTER DOMAIN n ADD CONSTRAINT c CHECK (VALUE > 0) NOT VALID; ALTER DOMAIN n ADD CONSTRAINT d CHECK (VALUE > 1) NOT VALID;
ALTER DOMAIN n VALIDATE CONSTRAINT c;`,
			[]string{
				"check|public.t|c|a|", "check|public.t|d|a|", "column|public.t|1|a|integer||", "domain|public.n|integer|||c,d",
				"1.sql:2: table t: constraint c no inherit",
				"1.sql:2: table t: constraint d not valid",
				"1.sql:5: domain n: constraint d not valid",
			},
		},
		{
			"VALIDATE CONSTRAINT is listed if dob could not read the constraint",
			`CREATE TABLE t (a int);
CREATE TABLE u (LIKE t);
ALTER TABLE t ADD CONSTRAINT c FOREIGN KEY (a) REFERENCES u (a) NOT VALID;
ALTER TABLE t VALIDATE CONSTRAINT c;
ALTER TABLE u VALIDATE CONSTRAINT c;`,
			[]string{
				"column|public.t|1|a|integer||",
				"1.sql:2: table u: LIKE t",
				"1.sql:3: table t: CONSTRAINT c FOREIGN KEY (a) REFERENCES u (a) NOT VALID",
				"1.sql:4: table t: VALIDATE CONSTRAINT c",
				"1.sql:5: table u: VALIDATE CONSTRAINT c",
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
		{"CREATE TABLE t (a int, a text)", `1.sql:1: column "a" already exists in t`},
		{"ALTER TABLE t ADD COLUMN a int", "1.sql:1: table t does not exist"},
		{"CREATE TABLE t (a int);\nALTER TABLE t DROP COLUMN nope", `1.sql:2: column "nope" does not exist in t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t RENAME nope TO b", `1.sql:2: column "nope" does not exist in t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t ALTER nope SET NOT NULL", `1.sql:2: column "nope" does not exist in t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t ADD COLUMN a int", `1.sql:2: column "a" already exists in t`},
		{"CREATE TABLE t (a int, b int);\nALTER TABLE t RENAME a TO b", `1.sql:2: column "b" already exists in t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t DROP CONSTRAINT nope", `1.sql:2: constraint "nope" does not exist on t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t RENAME CONSTRAINT nope TO b", `1.sql:2: constraint "nope" does not exist on t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t VALIDATE CONSTRAINT nope", `1.sql:2: constraint "nope" does not exist on t`},
		{"CREATE TABLE t (a int);\nALTER TABLE t ADD UNIQUE USING INDEX nope", "1.sql:2: index nope does not exist on t"},
		{"CREATE TABLE t (a int);\nALTER TABLE t ALTER a DROP IDENTITY", `1.sql:2: column "a" of t has no identity`},
		{"CREATE TABLE t (a int);\nALTER TABLE t ALTER a DROP EXPRESSION", `1.sql:2: column "a" of t is not generated`},
		{"CREATE TABLE t (a int); CREATE TABLE u (a int);\nALTER TABLE t RENAME TO u", "1.sql:2: u already exists"},
		{"CREATE TABLE t (a int); CREATE TABLE u (a int);\nALTER TABLE t DETACH PARTITION u", "1.sql:2: u is not a partition of t"},
		{
			"CREATE TABLE t (a int, b int GENERATED ALWAYS AS (a * 2) STORED);\nALTER TABLE t DROP COLUMN a",
			`1.sql:2: column "a" of t is still used by the generated column "b"`,
		},
		{"ALTER INDEX i RENAME TO j", "1.sql:1: index i does not exist"},
		{"CREATE TABLE t (a int UNIQUE);\nALTER INDEX t_a_key RENAME TO t", "1.sql:2: t already exists"},
		{"CREATE TYPE e AS ENUM ('a');\nALTER TYPE e ADD VALUE 'a'", "1.sql:2: e already has the value 'a'"},
		{"CREATE TYPE e AS ENUM ('a');\nALTER TYPE e ADD VALUE 'b' AFTER 'c'", "1.sql:2: e has no value 'c'"},
		{"CREATE TYPE e AS ENUM ('a');\nALTER TYPE e RENAME VALUE 'b' TO 'c'", "1.sql:2: e has no value 'b'"},
		{"CREATE TYPE e AS ENUM (); CREATE TYPE f AS (a int);\nALTER TYPE e RENAME TO f", "1.sql:2: f already exists"},
		{"CREATE TYPE f AS (a int);\nALTER TYPE f DROP ATTRIBUTE b", `1.sql:2: attribute "b" does not exist in f`},
		{"CREATE TYPE f AS (a int);\nALTER TYPE f ADD ATTRIBUTE a text", `1.sql:2: attribute "a" already exists in f`},
		{"CREATE DOMAIN d AS int;\nALTER DOMAIN d DROP CONSTRAINT nope", `1.sql:2: constraint "nope" does not exist on d`},
		{"CREATE DOMAIN d AS int;\nALTER DOMAIN d VALIDATE CONSTRAINT nope", `1.sql:2: constraint "nope" does not exist on d`},
		{"DROP TABLE t", "1.sql:1: table t does not exist"},
		{"DROP INDEX i", "1.sql:1: index i does not exist"},
		{"CREATE TYPE e AS ENUM (); CREATE TABLE t (a e[]);\nDROP TYPE e", `1.sql:2: type e is still used by the column "a" of t`},
		{"CREATE TYPE e AS ENUM (); CREATE TYPE f AS (a e);\nDROP TYPE e", `1.sql:2: type e is still used by the attribute "a" of f`},
		{"CREATE DOMAIN d AS int; CREATE DOMAIN e AS d;\nDROP DOMAIN d", "1.sql:2: type d is still used by e"},
		{"CREATE TABLE s.t (a int);\nDROP SCHEMA s", "1.sql:2: schema s still has s.t"},
		{"COMMENT ON TABLE t IS 'x'", "1.sql:1: table t does not exist"},
		{"CREATE TABLE t (a int);\nCOMMENT ON COLUMN t.b IS 'x'", `1.sql:2: column "b" does not exist in t`},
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

// A statement can end anywhere, for example in a file for another database.
func TestCutStatements(t *testing.T) {
	files, err := filepath.Glob("testdata/*/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		tokens, err := lexer.Lex(string(src))
		if err != nil {
			t.Fatal(err)
		}
		c := &catalog.Catalog{}
		for _, stmt := range lexer.Statements(tokens) {
			for n := 1; n <= len(stmt); n++ {
				c.Apply(file, stmt[:n:n]) // must not panic
			}
		}
	}
}
