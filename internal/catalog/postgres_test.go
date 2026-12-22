package catalog_test

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/josecabralf/dob/internal/catalog"
	"github.com/josecabralf/dob/internal/migrations"
)

//go:embed testdata/facts.sql
var factsQuery string

var container string

func TestMain(m *testing.M) {
	code := m.Run()
	if container != "" {
		exec.Command("docker", "rm", "--force", container).Run()
	}
	os.Exit(code)
}

// startPostgres starts one container for all tests of this run.
var startPostgres = sync.OnceValue(func() error {
	name := fmt.Sprintf("dob-test-%d", os.Getpid())
	// Everything goes through docker exec, so the container needs no network.
	out, err := exec.Command("docker", "run", "--detach", "--rm", "--network", "none",
		"--name", name, "--env", "POSTGRES_PASSWORD=x", "postgres:17").CombinedOutput()
	if err != nil {
		return fmt.Errorf("docker run: %v\n%s", err, out)
	}
	container = name
	for range 300 {
		logs, _ := exec.Command("docker", "logs", name).CombinedOutput()
		// The image starts Postgres twice. The first one only sets up the cluster.
		if bytes.Count(logs, []byte("ready to accept connections")) >= 2 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("postgres is not ready after 30 seconds")
})

func psql(t *testing.T, database, input string) string {
	t.Helper()
	cmd := exec.Command("docker", "exec", "--interactive", container, "psql", "--username=postgres",
		"--dbname="+database, "--quiet", "--no-align", "--tuples-only", "--set=ON_ERROR_STOP=1")
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("psql: %v\n%s", err, &stderr)
	}
	return string(out)
}

// postgresFacts applies the migrations to a new database and describes the result.
func postgresFacts(t *testing.T, database string, dirs []migrations.Dir) []string {
	t.Helper()
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("docker is not available")
	}
	if err := startPostgres(); err != nil {
		t.Fatal(err)
	}
	psql(t, "postgres", "CREATE DATABASE "+database)
	for _, dir := range dirs {
		for _, file := range dir.Files {
			src, err := os.ReadFile(filepath.Join(dir.Path, file))
			if err != nil {
				t.Fatal(err)
			}
			psql(t, database, migrations.ForwardPart(string(src)))
		}
	}
	lines := strings.Split(strings.TrimSpace(psql(t, database, factsQuery)), "\n")
	for i, line := range lines {
		lines[i] = dobTypeNames(line)
	}
	slices.Sort(lines)
	return lines
}

var withTimeZone = regexp.MustCompile(`\b(time|timestamp)(\(\d\))? with time zone`)

func dobTypeNames(line string) string {
	line = withTimeZone.ReplaceAllString(line, "${1}tz${2}")
	return strings.NewReplacer(
		" without time zone", "", "character varying", "varchar", "bit varying", "varbit", "character(", "char(",
	).Replace(line)
}

// catalogFacts describes the catalog in the format of testdata/facts.sql.
func catalogFacts(c *catalog.Catalog) []string {
	var facts []string
	add := func(parts ...any) {
		var line []string
		for _, part := range parts {
			line = append(line, fmt.Sprint(part))
		}
		facts = append(facts, strings.Join(line, "|"))
	}
	full := func(name catalog.QName) string { return name.Schema + "." + name.Name }
	yesNo := func(b bool, yes string) string {
		if b {
			return yes
		}
		return ""
	}
	for _, t := range c.Tables {
		owner := t // of the columns
		for owner.Parent != nil {
			owner = owner.Parent
		}
		for i, col := range owner.Columns {
			value := string(col.Identity)
			switch {
			case col.Identity == catalog.Serial || col.Default != nil:
				value = "default"
			case col.Generated != nil:
				value = "generated"
			}
			add("column", full(t.QName), i+1, col.Name, col.Type, yesNo(col.NotNull, "not null"), value)
		}
		for _, con := range t.Constraints {
			columns := namesOf(con.Columns)
			if con.Kind == catalog.Check {
				slices.Sort(columns)
			}
			ref := ""
			if con.Ref != nil {
				ref = full(con.Ref.Table.QName) + "(" + strings.Join(namesOf(con.Ref.Columns), ",") + ")" +
					yesNo(con.Ref.OnDelete != "", " on delete "+con.Ref.OnDelete) +
					yesNo(con.Ref.OnUpdate != "", " on update "+con.Ref.OnUpdate)
			}
			add(con.Kind, full(t.QName), con.Name, strings.Join(columns, ","), ref)
		}
		for _, index := range t.Indexes {
			var columns []string
			for _, col := range index.Columns {
				if col == nil {
					columns = append(columns, "()")
				} else {
					columns = append(columns, col.Name)
				}
			}
			add("index", full(t.QName), index.Name, index.Method, yesNo(index.Unique, "unique"),
				strings.Join(columns, ","), yesNo(index.Where != nil, "where"))
		}
	}
	for _, typ := range c.Types {
		switch typ.Kind {
		case catalog.Enum:
			add("enum", full(typ.QName), strings.Join(typ.Values, ","))
		case catalog.Composite:
			var fields []string
			for _, f := range typ.Fields {
				fields = append(fields, f.Name+" "+f.Type.String())
			}
			add("composite", full(typ.QName), strings.Join(fields, ","))
		case catalog.Domain:
			var checks []string
			for _, con := range typ.Checks {
				checks = append(checks, con.Name)
			}
			slices.Sort(checks)
			add("domain", full(typ.QName), typ.Base, yesNo(typ.NotNull, "not null"),
				yesNo(typ.Default != nil, "default"), strings.Join(checks, ","))
		}
	}
	slices.Sort(facts)
	return facts
}

func namesOf(columns []*catalog.Column) []string {
	var names []string
	for _, col := range columns {
		names = append(names, col.Name)
	}
	return names
}

// diff returns the lines that only dob has with "<" and those that only Postgres has with ">".
func diff(dob, postgres []string) []string {
	var out []string
	for _, line := range dob {
		if !slices.Contains(postgres, line) {
			out = append(out, "< "+line)
		}
	}
	for _, line := range postgres {
		if !slices.Contains(dob, line) {
			out = append(out, "> "+line)
		}
	}
	return out
}

// TestPostgres compares the catalog with a real Postgres that ran the same migrations.
// Every difference must be on an object that dob lists as not modelled.
func TestPostgres(t *testing.T) {
	tests := []struct {
		fixture string
		dirs    []string // inside the fixture, or nil for the fixture itself
		listed  []string
		differs []string
	}{
		{
			fixture: "alter_table",
			listed: []string{
				`63: table props: column i COLLATE "C"`,
				"59: table props: column e SET START WITH 10",
				"62: table props: column h (START WITH 5)",
				"65: table props: ALTER i SET STATISTICS 100",
				"76: table keyed: constraint late no inherit",
				"76: table keyed: constraint late not valid",
				"76: table keyed: EXCLUDE USING btree (b WITH =)",
				"79: table keyed: DROP CONSTRAINT keyed_b_excl",
				"93: view w",
				"96: ALTER TABLE w RENAME COLUMN one TO two",
				"97: table v: ENABLE ROW LEVEL SECURITY",
				"2_partitions.sql:9: table logs_2: column note null, default 'y'",
				"2_partitions.sql:9: table logs_2: check (note <> '')",
				"2_partitions.sql:9: table logs_2: index (id)",
				"2_partitions.sql:13: table logs_first: ALTER COLUMN note SET DEFAULT 'z'",
				"2_partitions.sql:14: table logs_first: ADD CONSTRAINT own CHECK (extra > 0)",
				"2_partitions.sql:15: table logs_first: DROP CONSTRAINT own",
				"2_partitions.sql:17: table logs_first: detached from logs",
				"2_partitions.sql:19: table logs_first: DROP CONSTRAINT logs_1_pkey",
			},
			differs: []string{
				"> check|public.logs_first|logs_id_check|log_id|",
				"> index|public.logs_first|logs_1_note_idx|btree||note|",
			},
		},
		{
			fixture: "comments",
		},
		{
			fixture: "alter",
			listed: []string{
				"2.sql:14: table d: LIKE b INCLUDING ALL",
				"2.sql:15: table e: AS SELECT id FROM b",
			},
			differs: []string{
				"> column|public.d|1|id|bigint|not null|identity by default",
				"> column|public.d|2|a_id|integer||",
				"> column|public.d|3|a2|integer||",
				"> column|public.d|4|tags|text[]||",
				"> column|public.d|5|price|numeric(12,4)||",
				"> column|public.d|6|c_id|integer||",
				"> column|public.e|1|id|bigint||",
				"> index|public.d|d_a_id_idx|btree||a_id|",
				"> index|public.d|d_c_id_idx|btree|unique|c_id|where",
				"> index|public.d|d_lower_a_id_idx|btree||(),a_id|",
				"> primary key|public.d|d_pkey|id|",
			},
		},
		{
			fixture: "drop",
			listed: []string{
				"48: function g",
				"49: function g",
				"52: table c: trigger t2",
				"64: DROP FUNCTION h CASCADE",
				"83: table child: INHERITS (base)",
				"84: DROP TABLE base CASCADE",
				"87: view on_b",
				"88: table b: DROP COLUMN gone CASCADE",
				"90: table copied: LIKE b INCLUDING ALL",
				"91: DROP INDEX copied_n_idx",
			},
			differs: []string{
				"< column|public.child|1|extra|integer||",
				"> column|public.copied|1|id|integer|not null|",
				"> column|public.copied|2|a_id|integer||",
				"> column|public.copied|3|n|integer||",
				"> primary key|public.copied|copied_pkey|id|",
			},
		},
		{
			fixture: "alter_other",
			listed: []string{
				`28: composite mood: ADD ATTRIBUTE c text COLLATE "C"`,
				"52: view renamed.v",
				"57: view v",
				"60: materialized view mv2",
				"63: sequence seq2",
				"65: ALTER SEQUENCE seq2 RESTART WITH 5",
				"66: type span2",
				"69: CREATE INDEX ON mv2 (one)",
			},
		},
		{
			fixture: "shop",
			dirs:    []string{"db/core", "db/billing", "db/support"},
			listed:  []string{"db/billing/00002_amounts.sql:10: view billing.unpaid"},
		},
		{
			fixture: "names",
			listed:  []string{"10: view clash_e_key"},
		},
		{
			fixture: "syntax",
			listed: []string{
				"3: function f",
				"4: function g",
				`8: table d1: column c COLLATE "C"`,
				"14: table d1: constraint o_u deferrable initially deferred",
				"15: table d1: constraint d1_p_fkey match full",
				"15: table d1: constraint d1_p_fkey deferrable",
				"22: table ex: EXCLUDE USING gist (r WITH &&)",
				"22: table ex: constraint ex_id_key nulls not distinct",
				"26: DO $x$ BEGIN PERFORM 1; END $x$",
				"2.sql:1: table d1: constraint ck not valid",
				"2.sql:3: table d1: ENABLE ROW LEVEL SECURITY",
			},
			differs: []string{"> index|public.ex|ex_r_excl|gist||r|"},
		},
		{
			fixture: "tables",
			listed: []string{
				"3: type span",
				"28: table same_keys: constraint same_keys_c_key1 deferrable",
				"29: table same_keys: constraint same_keys_c_key2 nulls not distinct",
				"30: table same_keys: constraint same_keys_c_b_key INCLUDE (b)",
				"36: table inheriting: INHERITS (base)",
				"36: table inheriting: UNIQUE (note)",
				"37: table typed: OF pair (PRIMARY KEY (x))",
				"38: table copied: LIKE base INCLUDING ALL",
				"38: table copied: UNIQUE (note)",
				"39: table queried: AS SELECT id FROM base",
				"40: table queried_names: a",
				"40: table queried_names: b",
				"40: table queried_names: AS SELECT id, note FROM base",
				"41: table selected: SELECT id AS chosen INTO selected FROM base",
				"42: table copied: index copied_note",
				"43: table to_copied: column id REFERENCES copied (id)",
				"48: table events_rest: (CONSTRAINT short CHECK (length(kind) < 9))",
				"51: table events_a_1: index events_a_1_kind",
				"53: materialized view notes",
				"54: CREATE UNIQUE INDEX notes_id ON notes (id)",
				"65: table types: column ak (START WITH 5)",
				`66: table types: column al COLLATE "C"`,
			},
			differs: []string{
				"< column|public.copied|1|extra|integer||",
				"< column|public.inheriting|1|extra|integer||",
				"> column|public.copied|1|id|integer|not null|",
				"> column|public.copied|2|note|text||",
				"> column|public.copied|3|extra|integer||",
				"> column|public.inheriting|1|id|integer|not null|",
				"> column|public.inheriting|2|note|text||",
				"> column|public.inheriting|3|extra|integer||",
				"> column|public.queried_names|1|a|integer||",
				"> column|public.queried_names|2|b|text||",
				"> column|public.queried|1|id|integer||",
				"> column|public.selected|1|chosen|integer||",
				"> column|public.typed|1|x|integer|not null|",
				"> column|public.typed|2|y|text||",
				"> foreign key|public.to_copied|to_copied_id_fkey|id|public.copied(id)",
				"> index|public.copied|copied_note|btree||note|",
				"> primary key|public.copied|copied_pkey|id|",
				"> primary key|public.typed|typed_pkey|x|",
				"> unique|public.copied|copied_note_key|note|",
				"> unique|public.inheriting|inheriting_note_key|note|",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			root := filepath.Join("testdata", tt.fixture)
			paths := []string{root}
			if tt.dirs != nil {
				paths = nil
			}
			for _, dir := range tt.dirs {
				paths = append(paths, filepath.Join(root, dir))
			}
			c, dirs, err := migrations.ReadDirs(paths)
			if err != nil {
				t.Fatal(err)
			}
			var listed []string
			for _, u := range c.Unmodelled {
				line := strings.TrimPrefix(u.String(), root+"/")
				listed = append(listed, strings.TrimPrefix(line, "1.sql:"))
			}
			if !slices.Equal(listed, tt.listed) {
				t.Errorf("not modelled:\n%s\nwant:\n%s", strings.Join(listed, "\n"), strings.Join(tt.listed, "\n"))
			}
			got := diff(catalogFacts(c), postgresFacts(t, tt.fixture, dirs))
			if !slices.Equal(got, tt.differs) {
				t.Errorf("differences (< dob, > Postgres):\n%s\nwant:\n%s",
					strings.Join(got, "\n"), strings.Join(tt.differs, "\n"))
			}
		})
	}
}
