package mermaid

import (
	"slices"
	"strings"
	"testing"

	"github.com/josecabralf/dob/internal/catalog"
)

// tableLines folds one file and returns the lines of the output from the first table on.
func tableLines(t *testing.T, sql string) string {
	t.Helper()
	c := &catalog.Catalog{}
	if err := c.Fold("1.sql", sql); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Render(&out, c, nil); err != nil {
		t.Fatal(err)
	}
	_, tables, _ := strings.Cut(out.String(), "\n\n")
	return strings.TrimSuffix(tables, "```\n")
}

func TestRenderTables(t *testing.T) {
	tests := []struct{ name, sql, want string }{
		{
			"names that mermaid rejects",
			`CREATE TABLE t (pk int, "FK" fk, "2fa" "2x", "Odd Name" text, "ñ" text, uk_ int, "-" int);`,
			`"t" {
  integer _pk "named 'pk', null"
  _fk _FK "named 'FK', null"
  _2x _2fa "named '2fa', null"
  text Odd_Name "named 'Odd Name', null"
  text _ "named 'ñ', null"
  integer uk_ "null"
  integer _- "named '-', null"
}
`,
		},
		{
			"table names that mermaid rejects",
			`CREATE TABLE "a%b\c""d" (id int PRIMARY KEY); CREATE TABLE "x y" (a int REFERENCES "a%b\c""d");`,
			`%%   named 'a%b\c"d'
"a_b_c_d" {
  integer id PK
}

"x y" {
  integer a FK "null"
}
"a_b_c_d" |o--o{ "x y" : "a -> id"
`,
		},
		{
			"text that would end a line, the block, or the diagram",
			"CREATE TABLE t (a text NOT NULL DEFAULT 'x\r\ny' CHECK (a <> '```\n%%{'), b text DEFAULT 'say \"hi\"');",
			`%%   check (a <> '''' %% {')
"t" {
  text a "default 'x y'"
  text b "null, default 'say 'hi''"
}
`,
		},
		{
			"both ends of a relationship",
			`CREATE TABLE p (id int PRIMARY KEY, "Code" int UNIQUE);
			CREATE TABLE required_one (id int PRIMARY KEY REFERENCES p);
			CREATE TABLE optional_many (a int REFERENCES p ("Code"), b int);
			CREATE TABLE part (a int NOT NULL REFERENCES p);
			CREATE UNIQUE INDEX ON part (a) WHERE a > 1;`,
			`"optional_many" {
  integer a FK "null"
  integer b "null"
}
"p" |o--o{ "optional_many" : "a -> 'Code'"

"p" {
  integer id PK
  integer Code UK "null"
}

%%   unique index (a) where a > 1
"part" {
  integer a FK
}
"p" ||--o{ "part" : "a -> id"

"required_one" {
  integer id PK, FK
}
"p" ||--o| "required_one" : "id -> id"
`,
		},
		{
			"unique indexes",
			`CREATE TABLE t (a int, b int, c text);
			CREATE UNIQUE INDEX ON t (a);
			CREATE UNIQUE INDEX ON t (b DESC);
			CREATE UNIQUE INDEX ON t (lower(c));`,
			`%%   unique index (b DESC)
%%   unique index (lower(c))
"t" {
  integer a UK "null"
  integer b UK "null"
  text c "null"
}
`,
		},
		{
			"expressions keep their text but lose extra whitespace",
			`CREATE TABLE t (Amount int, "Max" int, CHECK (  Amount
				<   "Max"  -- why
				OR Amount IS NULL ));`,
			`%%   check (amount < "Max" OR amount IS NULL)
"t" {
  integer amount "null"
  integer Max "null"
}
`,
		},
		{
			"expressions leave out the table name, which can change",
			`CREATE TABLE s.t (a int CHECK (t.a > 0), b int, CHECK (s.t.a < t.b AND x.a > 1));
			CREATE INDEX ON s.t ((t.a + b)) WHERE  s.t.b > 0;
			ALTER TABLE s.t RENAME TO u;
			ALTER TABLE s.u RENAME a TO "A";`,
			`%%   check ("A" > 0)
%%   check ("A" < b AND x.a > 1)
%%   index (("A" + b)) where b > 0
"s.u" {
  integer A "null"
  integer b "null"
}
`,
		},
		{
			"a default follows the names of enum values",
			`CREATE TYPE mood AS ENUM ('ok', 'bad');
			CREATE TABLE t (a mood DEFAULT 'bad', b mood DEFAULT 'bad'::mood, c text DEFAULT 'bad');
			ALTER TYPE mood RENAME VALUE 'bad' TO 'it''s bad';`,
			`"t" {
  mood a "null, default 'it''s bad'"
  mood b "null, default 'it''s bad'::mood"
  text c "null, default 'bad'"
}
`,
		},
		{
			"an added column of a partitioned table appears once",
			`CREATE TABLE t (at date) PARTITION BY RANGE (at);
			CREATE TABLE t_1 PARTITION OF t DEFAULT;
			ALTER TABLE t ADD COLUMN a int;
			ALTER TABLE t RENAME at TO "At";`,
			`%%   partition by range ("At")
%%     t_1 DEFAULT
"t" {
  date At "null"
  integer a "null"
}
`,
		},
		{
			"partitions",
			`CREATE TABLE s.t (at date) PARTITION BY RANGE (at);
			CREATE TABLE s.t_1 PARTITION OF s.t FOR VALUES FROM ('2020-01-01') TO ('2021-01-01') PARTITION BY HASH (at);
			CREATE TABLE s.t_1_a PARTITION OF s.t_1 FOR VALUES WITH (MODULUS 1, REMAINDER 0);
			CREATE TABLE s.rest PARTITION OF s.t DEFAULT;`,
			`%%   partition by range (at)
%%     s.t_1 FROM ('2020-01-01') TO ('2021-01-01'), partition by hash (at)
%%       s.t_1_a WITH (MODULUS 1, REMAINDER 0)
%%     s.rest DEFAULT
"s.t" {
  date at "null"
}
`,
		},
		{
			"a table known in part says so",
			`CREATE TABLE t AS SELECT 1;`,
			`%%   incomplete, see "Not modelled"
"t" {
}
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tableLines(t, tt.sql); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestRenderTypes(t *testing.T) {
	c := &catalog.Catalog{}
	err := c.Fold("1.sql", `CREATE TYPE span AS RANGE (subtype = int4);
		CREATE DOMAIN s.d AS citext DEFAULT 'a' NOT NULL CHECK (VALUE <> '') CHECK (length(VALUE) < 9);
		CREATE TYPE pair AS ("X" s.d, y geometry(Point, 4326)[]);
		CREATE TYPE mood AS ENUM ('it''s', 'b');
		CREATE TABLE t (a span, b pair, c s.missing, d citext);
		CREATE TABLE u (a t);`)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Render(&out, c, nil); err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(out.String(), "\n\n")
	_, types, _ := strings.Cut(header, "%% Types:\n")
	want := []string{
		"%%   enum mood: it's | b",
		`%%   composite pair: ("X" s.d, y geometry(Point,4326)[])`,
		"%%   domain s.d: citext not null default 'a' check (VALUE <> '') check (length(VALUE) < 9)",
		"%%   type citext: not defined in these migrations",
		"%%   type geometry: not defined in these migrations",
		"%%   type s.missing: not defined in these migrations",
	}
	if got := strings.Split(types, "\n"); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
