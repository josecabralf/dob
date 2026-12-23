package mermaid

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/josecabralf/dob/internal/catalog"
)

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
			"text that mermaid reads as something else",
			`CREATE TABLE t ("pk-a" int, "uk[]" int, a text DEFAULT '~ ~', b text DEFAULT '` + "x\u2028y" + `'); COMMENT ON TABLE t IS '<a href="x"';`,
			`%% t: <a href= "x"
"t" {
  integer _pk-a "named 'pk-a', null"
  integer _uk[] "named 'uk[]', null"
  text a "null, default '#126; #126;'"
  text b "null, default 'x y'"
}
`,
		},
		{
			"words that are not the column of that name",
			`CREATE TABLE s.s (day int, status s.status, at timestamp, "left" int,
				CHECK (at > now() - interval '7' day), CHECK (status <> 'paid'::s.status), CHECK ("left" > day));
			ALTER TABLE s.s RENAME day TO days; ALTER TABLE s.s RENAME status TO state;`,
			`%%   check (at > now() - interval '7' day)
%%   check (state <> 'paid'::s.status)
%%   check ("left" > days)
"s.s" {
  integer days "null"
  s_status state "null"
  timestamp at "null"
  integer left "null"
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
			`%%   check (amount < "Max" OR amount IS NULL) -- why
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
		-- How it goes.
		CREATE TYPE mood AS ENUM ('it''s', 'b');
		CREATE TYPE state AS ENUM ( -- Of a user.
			'on', -- Can log in.
			-- Cannot log in.
			'off'
		); -- Read by the API.
		ALTER TYPE state RENAME VALUE 'off' TO 'blocked';
		-- Where it is.
		CREATE TYPE place AS (
			city text, -- In English.
			code int);
		-- Above zero.
		CREATE DOMAIN positive AS int
			-- Zero means nothing.
			CHECK (VALUE > 0);
		COMMENT ON TYPE mood IS 'New.';
		CREATE DOMAIN small AS int; -- Old.
		COMMENT ON DOMAIN small IS 'Also new.';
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
		"%%   enum mood: it's | b -- New.",
		`%%   composite pair: ("X" s.d, y geometry(Point,4326)[])`,
		"%%   composite place: (city text, code integer) -- Where it is. city: In English",
		"%%   domain positive: integer check (VALUE > 0) -- Above zero. Zero means nothing.",
		"%%   domain s.d: citext not null default 'a' check (VALUE <> '') check (length(VALUE) < 9)",
		"%%   domain small: integer -- Also new.",
		"%%   enum state: on | blocked -- Of a user. Read by the API. on: Can log in; blocked: Cannot log in",
		"%%   type citext: not defined in these migrations",
		"%%   type geometry: not defined in these migrations",
		"%%   type s.missing: not defined in these migrations",
	}
	if got := strings.Split(types, "\n"); !slices.Equal(got, want) {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRenderCommentsFixture(t *testing.T) {
	src, err := os.ReadFile("../catalog/testdata/comments/1.sql")
	if err != nil {
		t.Fatal(err)
	}
	want := `%% t: table from COMMENT ON
%%   a: trailing a
%%   b: above b trailing b
%%   c: from COMMENT ON
%%   e: trailing e, no comma
%%   f: note for f
%%   check (a > 0) -- trailing check
"t" {
  integer a "null"
  numeric(10_2) b
  text c "null"
  text dd "null"
  text e "null"
  integer f "null"
}
`
	if got := tableLines(t, string(src)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderComments(t *testing.T) {
	tests := []struct{ name, sql, want string }{
		{
			"each constraint and index",
			`-- Header of the file.

-- About t.
CREATE TABLE t ( -- More about t.
    id int
        -- Inside the column.
        PRIMARY KEY, -- After the column.
    a int,
    b int,
    -- Why unique.
    UNIQUE (a),
    -- Why the pair.
    UNIQUE (a, b),
    FOREIGN KEY (b) REFERENCES t, -- Why the reference.
    CHECK (a > 0) -- Why positive.
    -- Attached to nothing.
); -- After t.
-- Why this index.
CREATE INDEX ON t (b); -- After the index.
-- Why unique again.
CREATE UNIQUE INDEX ON t (b);
CREATE UNIQUE INDEX ON t (id);`,
			`%% t: About t. More about t. After t.
%%   id: Inside the column. After the column.
%%   check (a > 0) -- Why positive.
%%   unique (a) -- Why unique.
%%   unique (a, b) -- Why the pair.
%%   foreign key (b) -- Why the reference.
%%   index (b) -- Why this index. After the index.
%%   unique index (b) -- Why unique again.
"t" {
  integer id PK, UK
  integer a UK "null"
  integer b FK, UK "null"
}
"t" |o--o| "t" : "b -> id"
`,
		},
		{
			"commas at the start of the line",
			`CREATE TABLE t (
    a int -- For a.
    -- For b.
  , b int
  , c int -- For c.
);`,
			`%%   a: For a.
%%   b: For b.
%%   c: For c.
"t" {
  integer a "null"
  integer b "null"
  integer c "null"
}
`,
		},
		{
			"only what an ALTER TABLE adds",
			`CREATE TABLE t (a int);
-- For b.
ALTER TABLE t ADD COLUMN b int; -- After b.
-- For the key.
ALTER TABLE t ADD CONSTRAINT k PRIMARY KEY (a);
-- History.
ALTER TABLE t
    -- For c.
    ADD COLUMN c int, -- After c.
    ADD COLUMN d int,
    ADD CHECK (c > 0); -- For the check.
-- History.
ALTER TABLE t DROP COLUMN d;
-- History.
ALTER TABLE t ALTER COLUMN b SET NOT NULL;
-- For the index.
CREATE UNIQUE INDEX i ON t (b, c);
ALTER TABLE t ADD UNIQUE USING INDEX i;`,
			`%%   b: For b. After b.
%%   c: For c. After c.
%%   primary key (a) -- For the key.
%%   check (c > 0) -- For the check.
%%   unique (b, c) -- For the index.
"t" {
  integer a PK
  integer b
  integer c "null"
}
`,
		},
		{
			"partitions, and tables with other notes",
			`-- All events.
CREATE TABLE "a%b" (at date, "x y" int /* Odd. */) PARTITION BY RANGE (at); -- One partition a year.
-- Never read.
CREATE TABLE old PARTITION OF "a%b" DEFAULT;
-- Copied.
CREATE TABLE c AS SELECT 1;`,
			`%% a%b: All events. One partition a year.
%%   named 'a%b'
%%   x y: Odd.
%%   partition by range (at)
%%     old DEFAULT -- Never read.
"a_b" {
  date at "null"
  integer x_y "named 'x y', null"
}

%% c: Copied.
%%   incomplete, see "Not modelled"
"c" {
}
`,
		},
		{
			"COMMENT ON",
			`-- Old.
CREATE TABLE s.t (
    a int, -- Old a.
    b int, -- Old b.
    c int -- Old c.
);
COMMENT ON TABLE s.t IS E'It\'s\n\tnew: \u00f1 \\ ''x''';
COMMENT ON COLUMN s.t.a IS 'It''s new.
Really.';
COMMENT ON COLUMN s.t.b IS NULL;
COMMENT ON COLUMN s.t.c IS $$New 'c'.$$;
COMMENT ON COLUMN s.t.c IS 'One '
    'two';
ALTER TABLE s.t RENAME a TO aa;`,
			`%% s.t: It's new: ñ \ 'x'
%%   aa: It's new. Really.
%%   c: One two
"s.t" {
  integer aa "null"
  integer b "null"
  integer c "null"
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
