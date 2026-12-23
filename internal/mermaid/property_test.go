package mermaid

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/josecabralf/dob/internal/catalog"
)

// The lines of the diagram as mermaid 11 reads them.
var (
	noteLine   = regexp.MustCompile(`^%% .`)
	entityLine = regexp.MustCompile(`^"([^"%\\\x00-\x1f]+)" \{$`)
	// After a "~", mermaid looks for a second one, in a time that doubles with each character.
	attributeLine = regexp.MustCompile(`^  ([A-Za-z_][\w()\[\]-]*) ([A-Za-z_][\w()\[\]-]*)` +
		`(?: (PK|FK|UK|PK, FK|PK, UK|FK, UK|PK, FK, UK))?(?: "([^"~]+)")?$`)
	relationshipLine = regexp.MustCompile(
		`^"([^"%\\\x00-\x1f]+)" ((?:\|\||\|o)(?:--|\.\.)(?:o\{|o\|)) "([^"%\\\x00-\x1f]+)" : "([^"]+)"$`)

	plainWord = regexp.MustCompile(`^[A-Za-z_][\w()\[\]-]*$`)
	keyWord   = regexp.MustCompile(`(?i)^(pk|fk|uk)\b`)

	// Mermaid removes comments and directives and changes the quotes in HTML tags before it looks at
	// lines. For JavaScript, U+2028 starts a line too.
	changedByMermaid = regexp.MustCompile(`%%\{|\r|(?m:^[^%\n].*[\x{2028}\x{2029}]\s*%%)|<\w+[^>]*="[^">\n]*\n[^">]*"[^>]*>`)
)

var hostileText = rapid.Map(rapid.SliceOfN(rapid.SampledFrom([]string{
	"a", "Z", "2", "_", "-", " ", ".", ",", ":", ";", "|", "#", "$$", "--", "/*", "(", ")", "[", "]", "{", "}",
	`"`, "'", `\`, "`", "```", "%", "%%", "%%{", "\n", "\r", "\r\n", "\t", "\x01", "\v", "\x7f", "ñ", "日", "=", ">",
	"pk", "FK", "~", "\u2028", "<a ", `="`,
}), 1, 5), func(pieces []string) string { return strings.Join(pieces, "") })

var hostileName = rapid.OneOf(rapid.SampledFrom([]string{"id", "a", "pk", "FK", "Uk", "2fa", "select"}), hostileText)

func quoted(names ...string) string {
	var all []string
	for _, name := range names {
		all = append(all, `"`+strings.ReplaceAll(name, `"`, `""`)+`"`)
	}
	return strings.Join(all, ", ")
}

func qualified(schema, name string) string { return quoted(schema) + "." + quoted(name) }

func literal(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

type drawnSchema struct {
	sql       string
	types     map[string]string
	relations map[string]string
	tables    []*drawnTable
}

type drawnTable struct {
	sqlName, name string
	columns       []drawnColumn
	primary       []string
	unique        [][]string
	references    []drawnReference
}

type drawnColumn struct {
	name, typ string
	null      bool
	fact      string
}

type drawnReference struct {
	columns, targets []string
	table            *drawnTable
	line, facts      string
}

func (t *drawnTable) integers() []string {
	var names []string
	for _, col := range t.columns {
		if col.typ == "integer" {
			names = append(names, col.name)
		}
	}
	return names
}

func (t *drawnTable) isNull(name string) bool {
	i := slices.IndexFunc(t.columns, func(col drawnColumn) bool { return col.name == name })
	return t.columns[i].null && !slices.Contains(t.primary, name)
}

func containsAll(names, part []string) bool {
	return !slices.ContainsFunc(part, func(name string) bool { return !slices.Contains(names, name) })
}

func drawSchema(t *rapid.T) *drawnSchema {
	distinct := func(least, most int, label string) []string {
		return rapid.SliceOfNDistinct(hostileName, least, most, rapid.ID[string]).Draw(t, label)
	}
	text := func(label string) string { return literal(hostileText.Draw(t, label)) }

	schema := rapid.SampledFrom([]string{"public", "s", `S "%`}).Draw(t, "schema")
	prefix := strings.TrimPrefix(schema+".", "public.")
	relations := distinct(3, 5, "enum, view, and tables")
	enum, value := qualified(schema, relations[0]), text("enum value")
	s := &drawnSchema{relations: map[string]string{}}
	s.types = rapid.MapOfN(rapid.StringMatching(`[u-z]`), rapid.StringMatching(`[a-z] %%\{[a-z]`), 0, 6).Draw(t, "types")
	s.sql = "CREATE SCHEMA IF NOT EXISTS " + quoted(schema) + ";\n" +
		"CREATE TYPE " + enum + " AS ENUM (" + value + ");\n" +
		"COMMENT ON TYPE " + enum + " IS " + text("comment") + ";\n" +
		"CREATE VIEW " + qualified(schema, relations[1]) + " AS SELECT 1;\n"

	for _, name := range relations[2:] {
		table := &drawnTable{sqlName: qualified(schema, name), name: prefix + name}
		s.tables = append(s.tables, table)
		var elements []string
		for i, name := range distinct(1, 5, "columns") {
			col := drawnColumn{name: name, typ: "integer", null: rapid.Bool().Draw(t, "null")}
			sqlType, option := "", ""
			switch rapid.IntRange(0, 12).Draw(t, "kind") {
			case 5:
				col.null = false
				col.fact, option = "identity always", "GENERATED ALWAYS AS IDENTITY"
			case 6:
				col.typ = "varchar(9)[]"
			case 7:
				col.typ, sqlType = prefix+relations[0], enum
				col.fact, option = "default "+value, "DEFAULT "+value
			case 8:
				col.typ = "text"
				value := text("default")
				col.fact, option = "default "+value, "DEFAULT "+value
			case 9:
				if i > 0 {
					col.typ = "boolean"
					expression := quoted(table.columns[0].name) + " IS NULL"
					col.fact, option = "generated as "+expression, "GENERATED ALWAYS AS ("+expression+") STORED"
				}
			}
			if !col.null {
				option += " NOT NULL"
			}
			table.columns = append(table.columns, col)
			elements = append(elements, quoted(name)+" "+cmp.Or(sqlType, col.typ)+" "+option)
		}
		var later []string
		constraint := func(sql string) {
			if rapid.Bool().Draw(t, "in CREATE TABLE") {
				elements = append(elements, sql)
			} else {
				later = append(later, "ALTER TABLE "+table.sqlName+" ADD "+sql)
			}
		}
		constraint("CHECK (" + quoted(table.columns[0].name) + " IS NOT NULL OR " + text("check") + " <> '')")
		keys := rapid.SliceOfNDistinct(rapid.Custom(func(t *rapid.T) []string {
			var names []string
			for _, col := range table.columns {
				names = append(names, col.name)
			}
			count := rapid.IntRange(1, min(2, len(names))).Draw(t, "count")
			return rapid.Permutation(names).Draw(t, "columns")[:count]
		}), 0, 3, func(key []string) string { return fmt.Sprintf("%q", key) }).Draw(t, "keys")
		for _, key := range keys {
			index := "CREATE UNIQUE INDEX ON " + table.sqlName
			switch rapid.IntRange(0, 5).Draw(t, "kind of key") {
			case 0, 1:
				if table.primary == nil {
					table.primary = key
					constraint("PRIMARY KEY (" + quoted(key...) + ")")
				}
			case 2:
				table.unique = append(table.unique, key)
				constraint("UNIQUE (" + quoted(key...) + ")")
			case 3:
				table.unique = append(table.unique, key)
				later = append(later, index+" ("+quoted(key...)+" DESC)")
			case 4:
				later = append(later, index+" ("+quoted(key...)+") WHERE "+quoted(key[0])+" IS NOT NULL")
			case 5:
				later = append(later, index+" ("+quoted(key...)+", (coalesce("+quoted(key[0])+", NULL)))")
			}
		}
		s.sql += "CREATE TABLE " + table.sqlName + " (" + strings.Join(elements, ",\n") + ");\n" +
			"COMMENT ON TABLE " + table.sqlName + " IS " + text("comment") + ";\n" +
			"COMMENT ON COLUMN " + table.sqlName + "." + quoted(table.columns[0].name) + " IS " + text("comment") + ";\n"
		for _, statement := range later {
			s.sql += statement + ";\n"
		}
	}
	s.drawReferences(t)
	return s
}

func (s *drawnSchema) drawReferences(t *rapid.T) {
	for _, table := range s.tables {
		var targets []drawnReference
		for _, target := range s.tables {
			for _, key := range slices.Concat([][]string{target.primary}, target.unique) {
				if len(key) > 0 && containsAll(target.integers(), key) && len(key) <= len(table.integers()) {
					targets = append(targets, drawnReference{table: target, targets: key})
				}
			}
		}
		if len(targets) == 0 {
			continue
		}
		for _, ref := range rapid.SliceOfN(rapid.SampledFrom(targets), 0, 3).Draw(t, "references") {
			ref.columns = rapid.Permutation(table.integers()).Draw(t, "columns")[:len(ref.targets)]
			if slices.ContainsFunc(table.references, func(other drawnReference) bool {
				return slices.Equal(other.columns, ref.columns)
			}) {
				continue
			}
			ref.line = "--"
			ref.facts = rapid.SampledFrom([]string{"", ", on delete cascade", ", on delete restrict, on update no action"}).Draw(t, "actions")
			if len(ref.columns) == 1 && rapid.Bool().Draw(t, "only in the config") {
				ref.line, ref.facts = "..", ", not enforced"
				s.relations[table.sqlName+"."+quoted(ref.columns...)] = ref.table.sqlName + "." + quoted(ref.targets...)
			} else {
				s.sql += "ALTER TABLE " + table.sqlName + " ADD FOREIGN KEY (" + quoted(ref.columns...) + ") REFERENCES " +
					ref.table.sqlName + " (" + quoted(ref.targets...) + ")" + strings.ReplaceAll(ref.facts, ",", "") + ";\n"
			}
			ref.facts = strings.TrimSuffix(ref.facts, ", on update no action")
			table.references = append(table.references, ref)
		}
	}
}

func (s *drawnSchema) render(t *rapid.T) string {
	return render(t, s.sql, s.types, s.relations)
}

func render(t rapid.TB, sql string, types, relations map[string]string) string {
	c := &catalog.Catalog{}
	if err := c.Fold("1.sql", sql); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	if _, err := c.DescribeTypes(types); err != nil {
		t.Fatal(err)
	}
	if warnings, err := c.AddRelations(relations); err != nil || warnings != nil {
		t.Fatal(warnings, err)
	}
	var out strings.Builder
	if err := Render(&out, c, nil); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func unreadable(output string) []string {
	block, isBlock := strings.CutPrefix(output, "```mermaid\nerDiagram\n")
	block, isClosed := strings.CutSuffix(block, "\n```\n")
	if !isBlock || !isClosed || strings.Contains(block, "```") {
		return []string{output}
	}
	parts := changedByMermaid.FindAllString(block, -1)
	for _, line := range strings.Split(block, "\n") {
		word := attributeLine.FindStringSubmatch(line)
		isColumn := word != nil && !keyWord.MatchString(word[1]) && !keyWord.MatchString(word[2])
		if !isColumn && line != "" && line != "}" && !noteLine.MatchString(line) && !entityLine.MatchString(line) &&
			!relationshipLine.MatchString(line) {
			parts = append(parts, line)
		}
	}
	return parts
}

func TestMermaidCanReadEveryDiagram(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := drawSchema(t)
		if parts := unreadable(s.render(t)); len(parts) > 0 {
			t.Fatalf("mermaid cannot read %q\nSQL:\n%s", parts, s.sql)
		}
	})
}

var (
	replacedInWord = regexp.MustCompile(`[^A-Za-z0-9()\[\]-]`)
	replacedInText = regexp.MustCompile("[\"'`%{_\\\\\\s\\x00-\\x1f\\x{2028}\\x{2029}]")
)

func keptInWord(name string) string { return replacedInWord.ReplaceAllString(name, "") }
func keptInText(text string) string { return replacedInText.ReplaceAllString(text, "") }

func (t *drawnTable) want() string {
	var lines []string
	if !entityLine.MatchString(`"` + t.name + `" {`) {
		lines = append(lines, "named "+keptInText(t.name))
	}
	lines = append(lines, "table "+keptInText(t.name))
	for _, col := range t.columns {
		var marks, facts []string
		if slices.Contains(t.primary, col.name) {
			marks = append(marks, "PK")
		}
		if slices.ContainsFunc(t.references, func(ref drawnReference) bool {
			return ref.line == "--" && slices.Contains(ref.columns, col.name)
		}) {
			marks = append(marks, "FK")
		}
		if slices.ContainsFunc(t.unique, func(key []string) bool { return slices.Equal(key, []string{col.name}) }) {
			marks = append(marks, "UK")
		}
		if !plainWord.MatchString(col.name) || keyWord.MatchString(col.name) {
			facts = append(facts, "named "+col.name)
		}
		if t.isNull(col.name) {
			facts = append(facts, "null")
		}
		if col.fact != "" {
			facts = append(facts, col.fact)
		}
		lines = append(lines, fmt.Sprintf("%s %s [%s] %s",
			keptInWord(col.typ), keptInWord(col.name), strings.Join(marks, ", "), keptInText(strings.Join(facts, ", "))))
	}
	var references []string
	for _, ref := range t.references {
		one, many := "||", "o{"
		if slices.ContainsFunc(ref.columns, t.isNull) {
			one = "|o"
		}
		for _, key := range slices.Concat([][]string{t.primary}, t.unique) {
			if key != nil && containsAll(ref.columns, key) {
				many = "o|"
			}
		}
		label := strings.Join(ref.columns, ", ") + " -> " + strings.Join(ref.targets, ", ") + ref.facts
		references = append(references, keptInText(ref.table.name)+" "+one+ref.line+many+" "+keptInText(t.name)+" "+keptInText(label))
	}
	slices.Sort(references)
	return strings.Join(append(lines, references...), "\n")
}

func describe(block string) string {
	named := regexp.MustCompile(`^%%   named '(.*)'$`)
	var lines, references []string
	for _, line := range strings.Split(block, "\n") {
		if m := named.FindStringSubmatch(line); m != nil {
			lines = append(lines, "named "+keptInText(m[1]))
		} else if m := entityLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, "table "+keptInText(m[1]))
		} else if m := attributeLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, fmt.Sprintf("%s %s [%s] %s", keptInWord(m[1]), keptInWord(m[2]), m[3],
				keptInText(strings.ReplaceAll(m[4], "#126;", "~"))))
		} else if m := relationshipLine.FindStringSubmatch(line); m != nil {
			references = append(references, fmt.Sprintf("%s %s %s %s", keptInText(m[1]), m[2], keptInText(m[3]), keptInText(m[4])))
		} else if !noteLine.MatchString(line) && line != "}" {
			lines = append(lines, "unknown "+line)
		}
	}
	slices.Sort(references)
	return strings.Join(append(lines, references...), "\n")
}

func TestDiagramShowsEachTableAsTheMigrationsLeaveIt(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := drawSchema(t)
		output := s.render(t)
		var got, want []string
		for _, block := range strings.Split(strings.TrimSuffix(output, "\n```\n"), "\n\n")[1:] {
			got = append(got, describe(block))
		}
		for _, table := range s.tables {
			want = append(want, table.want())
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("got:\n%s\nwant:\n%s\nSQL:\n%s\noutput:\n%s",
				strings.Join(got, "\n"), strings.Join(want, "\n"), s.sql, output)
		}
	})
}

func TestSameMigrationsGiveTheSameBytes(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := drawSchema(t)
		if first, second := s.render(t), s.render(t); first != second {
			t.Fatalf("first:\n%s\nsecond:\n%s", first, second)
		}
	})
}

var expressionWords = []string{
	"lower", "text", "date", "day", "now", "name", "year", "zone", "time", "varying", "precision", "id",
	"escape", "C", "Odd Name", "select",
	"unknown", "json", "object", "like", "is", "between", "days",
}

// Postgres does not take these as a column without quotes.
var quotedOnly = regexp.MustCompile(`^(time|C|Odd Name|select|like|is)$`)

var (
	checks = []string{
		`lower({s}) <> 'lower'`,
		`{s}::text = 'text' OR {n}::double precision > 1`,
		`cast({s} AS name) <> 'name' AND cast({s} AS character varying) <> ''`,
		`extract(year FROM {d}) > 2000 AND extract(day FROM {d}) > {n}`,
		`{d} > date '2020-01-01' AND {d}::date = {d}`,
		`{d} AT TIME ZONE 'zone' < now()`,
		`{s} COLLATE "C" > 'C' AND {s}=$$lower$$`,
		`CASE WHEN {n} > 0 THEN {s} = ANY (ARRAY['name', lower({s})]) ELSE {n}+{n}>-{n} END`,
		`pg_catalog.lower({s}) = substring({s} FROM 2 FOR {n})`,
		`{s} LIKE '%#%' ESCAPE '#'`,
		`({n} > 1) IS UNKNOWN`,
		`{s} IS JSON OBJECT`,
		`{s} LIKE {s}`,
		`{n} BETWEEN {n} AND 3 OR {s} IS NOT NULL`,
		`{d} > now() - interval '7' DAY`,
		`{d} > now() - interval '7 1' DAY TO HOUR AND {n} IS NOT NULL`,
		`{n} NOT BETWEEN 1 AND {n} AND NOT {n} > 5`,
		`{d} > date '2020-01-01' + make_interval(days => {n})`,
		`{n} OPERATOR(pg_catalog.+) {n} > 0`,
		`num_nonnulls({T}.*) > 0`,
	}
	defaults         = []string{`now()`, `date '2020-01-01'`, `'2020-01-01'::date`}
	generatedColumns = []string{
		`lower({s})`, `{s} || 'lower'`, `coalesce({s}, 'text')::text`, `CASE WHEN {n} > 0 THEN {s} END`,
	}
	partitionKeys = []string{
		``, `PARTITION BY RANGE ({N})`, `PARTITION BY LIST (lower({s}))`,
		`PARTITION BY RANGE (date_trunc('year', {d}), {N})`,
	}
	indexes = []string{
		`({N}, {S} DESC)`, `(lower({s}))`, `(({n} + 1), {N})`, `({S} text_pattern_ops)`,
		`(date_trunc('day', {d}))`, `({N}) INCLUDE ({S})`, `({N}) WHERE {s} <> 'name' AND {d} IS NULL`,
		`(({s}::text)) WHERE lower({s}) = 'lower'`,
	}
)

type drawnNames struct {
	schema, table, parent string
	columns               []string
}

// {N} is {n} where Postgres accepts no table name.
func (n drawnNames) fill(t *rapid.T, statements ...string) string {
	table := qualified(n.schema, n.table)
	sql := strings.NewReplacer("{table}", table, "{parent}", qualified(n.schema, n.parent),
		"{T}", quoted(n.table)).
		Replace(strings.Join(statements, ";\n") + ";\n")
	return regexp.MustCompile(`\{\w\}`).ReplaceAllStringFunc(sql, func(key string) string {
		name := n.columns[strings.Index("nsdgpx", strings.ToLower(key[1:2]))]
		forms := []string{quoted(name)}
		if !quotedOnly.MatchString(name) {
			forms = append(forms, name, strings.ToUpper(name))
		}
		if key != strings.ToUpper(key) {
			forms = append(forms, quoted(n.table)+"."+quoted(name), table+"."+quoted(name))
		}
		return rapid.SampledFrom(forms).Draw(t, "form")
	})
}

func (n drawnNames) renameTo(final drawnNames) string {
	var first, second string
	for i, name := range n.columns[:5] {
		table := qualified(n.schema, n.table)
		if i == 4 {
			table = qualified(n.schema, n.parent)
		}
		between := fmt.Sprintf("between_%d", i)
		first += "ALTER TABLE " + table + " RENAME " + quoted(name) + " TO " + between + ";\n"
		second += "ALTER TABLE " + table + " RENAME " + between + " TO " + quoted(final.columns[i]) + ";\n"
	}
	sql := first + second
	for _, names := range [][2]string{{n.table, final.table}, {n.parent, final.parent}} {
		if names[0] != names[1] {
			sql += "ALTER TABLE " + qualified(n.schema, names[0]) + " RENAME TO " + quoted(names[1]) + ";\n"
		}
		sql += "ALTER TABLE " + qualified(n.schema, names[1]) + " SET SCHEMA " + quoted(final.schema) + ";\n"
	}
	return sql
}

func drawHistory(t *rapid.T) (renamed, direct string) {
	one := func(items []string) string { return rapid.SampledFrom(items).Draw(t, "choice") }
	draw := func(label string) drawnNames {
		return drawnNames{
			schema:  one([]string{"public", "s"}),
			table:   one(expressionWords),
			parent:  one([]string{"p", "q"}),
			columns: rapid.Permutation(expressionWords).Draw(t, label)[:6],
		}
	}
	old, final := draw("old names"), draw("final names")

	statements := []string{
		"CREATE TABLE {parent} ({P} int PRIMARY KEY)",
		"CREATE TABLE {table} ({N} int, {S} text, {D} timestamp DEFAULT " + one(defaults) + ", {G} text GENERATED ALWAYS AS (" +
			one(generatedColumns) + ") STORED, CHECK (" + one(checks) + ")) " + one(partitionKeys),
		"CREATE INDEX ON {table} " + one(indexes),
		"ALTER TABLE {table} ADD CHECK (" + one(checks) + ")",
		"ALTER TABLE {table} ADD FOREIGN KEY ({N}) REFERENCES {parent} ({P})",
	}
	renamedAt := rapid.IntRange(2, len(statements)).Draw(t, "statements before the renames")
	before := slices.Insert(slices.Clone(statements[:renamedAt]), 2,
		"ALTER TABLE {table} ADD {X} int CHECK ({x} > 0)", "CREATE INDEX ON {table} ({X})")
	before = append(before, "ALTER TABLE {table} DROP {X}")

	schema := "CREATE SCHEMA s;\n"
	renamed = schema + old.fill(t, before...) + old.renameTo(final) + final.fill(t, statements[renamedAt:]...)
	direct = schema + final.fill(t, statements...)
	return renamed, direct
}

func TestRenamedAndDroppedNamesLeaveNoTrace(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		renamed, direct := drawHistory(t)
		got, want := render(t, renamed, nil, nil), render(t, direct, nil, nil)
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s\nSQL:\n%s", got, want, renamed)
		}
	})
}
