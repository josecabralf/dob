package catalog_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/catalog"
	"github.com/josecabralf/dob/internal/lexer"
	"pgregory.net/rapid"
)

type model struct {
	schemas []string
	tables  []*table
	types   []*userType
}

type table struct {
	catalog.QName
	columns      []column
	constraints  []constraint
	indexes      []index
	parent       string
	partitionKey string
}

type column struct {
	name, typ string
	notNull   bool
	value     string
}

type constraint struct {
	kind, name string
	columns    []string
}

type index struct {
	name    string
	columns []string
	unique  bool
	partial bool
}

type userType struct {
	catalog.QName
	kind   string
	parts  []string
	base   string
	value  string
	column string
}

func (m *model) table(name string) *table {
	for _, t := range m.tables {
		if full(t.QName) == name {
			return t
		}
	}
	t := &table{QName: parseName(name)}
	m.tables = append(m.tables, t)
	return t
}

func parseName(full string) catalog.QName {
	schema, name, _ := strings.Cut(full, ".")
	return catalog.QName{Schema: schema, Name: name}
}

func parseFacts(facts []string) model {
	var m model
	list := func(text string) []string {
		return strings.FieldsFunc(text, func(r rune) bool { return r == ',' })
	}
	for _, line := range facts {
		f := strings.Split(line, "|")
		switch f[0] {
		case "schema":
			m.schemas = append(m.schemas, f[1])
		case "column":
			t := m.table(f[1])
			t.columns = append(t.columns, column{f[3], f[4], f[5] != "", f[6]})
		case "primary key", "unique", "foreign key", "check":
			t := m.table(f[1])
			t.constraints = append(t.constraints, constraint{f[0], f[2], list(f[3])})
		case "index":
			t := m.table(f[1])
			t.indexes = append(t.indexes, index{f[2], list(f[5]), f[4] != "", f[6] != ""})
		case "partitioned":
			m.table(f[1]).partitionKey = f[2]
		case "partition":
			m.table(f[1]).parent = f[2]
		case "enum", "composite", "domain":
			t := &userType{QName: parseName(f[1]), kind: f[0], column: strings.TrimPrefix(f[1], "public.")}
			switch f[0] {
			case "enum":
				t.parts = list(f[2])
			case "composite":
				for _, attribute := range list(f[2]) {
					t.parts = append(t.parts, attribute[:strings.LastIndex(attribute, " ")])
				}
			case "domain":
				t.base = f[2]
				t.value = f[4]
				t.parts = list(f[5])
			}
			m.types = append(m.types, t)
		}
	}
	return m
}

// These include names that Postgres generates, so that names clash.
var (
	relationNames = []string{
		"t", "u", "v", "t_a", "t_a_key", "t_pkey", "t_a_idx", "t_check", "t_a_check", "t_b_fkey", "u_a_key1", "Order",
		strings.Repeat("long_", 12) + "abc", strings.Repeat("long_", 11) + "é",
	}
	columnNames = []string{
		"a", "b", "c", "a_b", "t", "E e", "select", strings.Repeat("column_", 8), "xx" + strings.Repeat("é", 31),
	}
	typeNames    = []string{"mood", "pos", "pair", "t", "t_a"}
	enumValues   = []string{"x", "y", "z", "a", "it's"}
	builtinTypes = []string{
		"integer", "bigint", "text", "numeric(8,2)", "varchar(9)", "timestamptz(3)", "integer[]",
	}
)

var quote = lexer.QuoteName

func quoteAll(names []string) string {
	var quoted []string
	for _, name := range names {
		quoted = append(quoted, quote(name))
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}

func literal(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func sql(name catalog.QName) string {
	if name.Schema == "public" {
		return quote(name.Name)
	}
	return quote(name.Schema) + "." + quote(name.Name)
}

func filter[E any](from []E, keep func(E) bool) []E {
	return slices.DeleteFunc(slices.Clone(from), func(e E) bool { return !keep(e) })
}

func pick[E any](s *sequence, from []E) E {
	if len(from) == 0 {
		s.Skip("nothing fits")
	}
	return rapid.SampledFrom(from).Draw(s.T, "pick")
}

func (s *sequence) one(of ...string) string { return pick(s, of) }

// rapid shrinks to the first element.
func (s *sequence) sometimes() bool { return pick(s, []bool{false, false, true}) }

func (s *sequence) maybe(text string) string {
	if s.sometimes() {
		return text
	}
	return ""
}

func (s *sequence) tableWhere(fits func(*table) bool) *table {
	return pick(s, filter(s.tables, fits))
}

func (s *sequence) ownTable() *table {
	return s.tableWhere(func(t *table) bool { return t.parent == "" })
}

func (s *sequence) typeOf(kind string) *userType {
	return pick(s, filter(s.types, func(t *userType) bool { return t.kind == kind }))
}

func (s *sequence) freeName(schema string, from []string) string {
	used := map[string]bool{}
	for _, t := range s.tables {
		if t.Schema != schema {
			continue
		}
		used[t.Name] = true
		for _, con := range t.constraints {
			used[con.name] = true
		}
		for _, index := range t.indexes {
			used[index.name] = true
		}
	}
	for _, t := range s.types {
		used[t.Name] = used[t.Name] || t.Schema == schema
	}
	return pick(s, filter(from, func(name string) bool { return !used[name] }))
}

func (t *table) columnType(name string) string {
	for _, col := range t.columns {
		if col.name == name {
			return col.typ
		}
	}
	return ""
}

func (s *sequence) freeColumn(t *table) string {
	return pick(s, filter(columnNames, func(name string) bool { return t.columnType(name) == "" }))
}

func (s *sequence) columnType() string {
	if len(s.types) > 0 && s.sometimes() {
		return pick(s, s.types).column
	}
	return pick(s, builtinTypes)
}

func (s *sequence) defaultFor(typ string) string {
	switch typ {
	case "integer", "bigint", "numeric(8,2)":
		return s.one("1", "1 + 2", "'5'")
	case "text", "varchar(9)":
		return s.one("'x'", "'a'::text")
	case "timestamptz(3)":
		return "now()"
	case "integer[]":
		return "'{}'"
	}
	for _, t := range s.types {
		switch {
		case t.column != typ:
		case t.kind == "domain":
			return s.defaultFor(t.base)
		case t.kind == "enum":
			value := literal(pick(s, t.parts))
			return s.one(value, value+"::"+sql(t.QName))
		}
	}
	return ""
}

func (s *sequence) condition(t *table) string {
	col := pick(s, t.columns)
	name := quote(col.name)
	options := []string{
		name + " IS NOT NULL",
		quote(t.Name) + "." + name + " IS NULL",
		"num_nonnulls(" + name + ", " + quote(pick(s, t.columns).name) + ") > 0",
		"num_nonnulls(" + name + ", " + literal(s.one("a", "x", "mood")) + ") > 1",
	}
	if col.typ == "integer" || col.typ == "bigint" {
		options = append(options, name+" > 0", "("+name+" + 1) > 2")
	}
	for _, typ := range s.types {
		if typ.kind == "enum" && typ.column == col.typ {
			options = append(options, name+" = "+literal(typ.parts[0])+"::"+sql(typ.QName))
		}
	}
	return pick(s, options)
}

func (s *sequence) generated(t *table) string {
	plain := filter(t.columns, func(col column) bool { return col.value != "generated" })
	if len(plain) == 0 {
		return ""
	}
	return "num_nonnulls(" + quote(pick(s, plain).name) + ", " + quote(pick(s, plain).name) + ")"
}

func (s *sequence) constraintName(t *table) string {
	if !s.sometimes() {
		return ""
	}
	return "CONSTRAINT " + quote(s.freeName(t.Schema, relationNames)) + " "
}

func (t *table) hasPrimary() bool {
	return slices.ContainsFunc(t.constraints, func(con constraint) bool { return con.kind == "primary key" })
}

// Postgres needs the partition key in every key of a partitioned table.
func (t *table) canBeKey(col string) bool {
	return t.partitionKey == "" || t.partitionKey == col
}

func (s *sequence) keyColumns(t *table) []string {
	first := t.partitionKey
	if first == "" {
		first = pick(s, t.columns).name
	}
	if second := pick(s, t.columns).name; second != first && s.sometimes() {
		return []string{first, second}
	}
	return []string{first}
}

func (s *sequence) reference(t *table, from []column) (columns []string, clause string) {
	type key struct {
		table   *table
		primary bool
		columns []string
	}
	var keys []key
	add := func(target *table, primary bool, columns []string) {
		for _, name := range columns {
			if !slices.ContainsFunc(from, func(col column) bool { return col.typ == target.columnType(name) }) {
				return
			}
		}
		keys = append(keys, key{target, primary, columns})
	}
	others := filter(s.tables, func(other *table) bool { return other.QName != t.QName })
	for _, target := range append([]*table{t}, others...) {
		for _, con := range target.constraints {
			if con.kind == "primary key" || con.kind == "unique" {
				add(target, con.kind == "primary key", con.columns)
			}
		}
		for _, index := range target.indexes {
			if index.unique && !index.partial {
				add(target, false, index.columns)
			}
		}
	}
	if len(keys) == 0 {
		return nil, ""
	}
	to := pick(s, keys)
	target := slices.Clone(to.columns)
	reversed := len(target) > 1 && s.sometimes()
	if reversed {
		slices.Reverse(target)
	}
	for _, name := range target {
		same := filter(from, func(col column) bool { return col.typ == to.table.columnType(name) })
		columns = append(columns, pick(s, same).name)
	}
	clause = "REFERENCES " + sql(to.table.QName)
	if !to.primary || reversed || s.sometimes() {
		clause += " " + quoteAll(target)
	}
	clause += s.one("", " ON DELETE CASCADE", " ON DELETE SET NULL", " ON DELETE RESTRICT", " ON DELETE NO ACTION")
	if slices.ContainsFunc(from, func(col column) bool { return col.value == "generated" }) {
		return columns, clause
	}
	return columns, clause + s.one("", "", " ON UPDATE CASCADE", " ON UPDATE SET DEFAULT")
}

func (s *sequence) columnDefinition(t *table) string {
	col := column{name: s.freeColumn(t), typ: s.columnType()}
	typ, options := col.typ, ""
	switch s.one("", "", "null", "not null", "default", "identity", "serial", "generated") {
	case "null":
		options = " NULL"
	case "not null":
		options = s.one("", " CONSTRAINT filled") + " NOT NULL"
	case "default":
		if value := s.defaultFor(col.typ); value != "" {
			options = " DEFAULT " + value + s.maybe(" NOT NULL")
			col.value = "default"
		}
	case "identity":
		col.typ = s.one("integer", "bigint")
		typ, options = col.typ, " GENERATED "+s.one("ALWAYS", "BY DEFAULT")+" AS IDENTITY"
	case "serial":
		typ, col.typ = "serial", "integer"
	case "generated":
		if expression := s.generated(t); expression != "" {
			col.typ, col.value = "integer", "generated"
			typ, options = col.typ, " GENERATED ALWAYS AS ("+expression+") STORED"
		}
	}
	t.columns = append(t.columns, col)
	for range 2 {
		if !s.sometimes() {
			continue
		}
		kind := s.one("check", "unique", "primary key", "foreign key")
		name := s.constraintName(t)
		switch {
		case kind == "check":
			options += " " + name + "CHECK (" + s.condition(t) + ")"
		case kind == "foreign key":
			if columns, clause := s.reference(t, []column{col}); len(columns) == 1 {
				options += " " + name + clause
			}
		case !t.canBeKey(col.name) || kind == "primary key" && t.hasPrimary():
		default:
			options += " " + name + strings.ToUpper(kind)
			t.constraints = append(t.constraints, constraint{kind: kind, columns: []string{col.name}})
		}
	}
	return quote(col.name) + " " + typ + options
}

func (s *sequence) tableConstraint(t *table) string {
	kind := s.one("check", "unique", "primary key", "foreign key")
	name := s.constraintName(t)
	if kind == "foreign key" {
		if columns, clause := s.reference(t, t.columns); clause != "" {
			return name + "FOREIGN KEY " + quoteAll(columns) + " " + clause
		}
	}
	if kind == "unique" || kind == "primary key" && !t.hasPrimary() {
		columns := s.keyColumns(t)
		t.constraints = append(t.constraints, constraint{kind: kind, columns: columns})
		return name + strings.ToUpper(kind) + " " + quoteAll(columns)
	}
	return name + "CHECK (" + s.condition(t) + ")"
}

func (s *sequence) bound() string {
	n := pick(s, []int{0, 1, 2, 3, 4, 5, 6, 7})
	return s.one(fmt.Sprintf("FOR VALUES FROM (%d) TO (%d)", n, n+1), "DEFAULT")
}

func (s *sequence) cascade() (string, tolerate) {
	if s.sometimes() {
		return " CASCADE", cascadeToExpression
	}
	return "", nil
}

type tableChange func(*sequence, *table) (string, tolerate)

var tableChanges = map[string]tableChange{
	"add column": func(s *sequence, t *table) (string, tolerate) {
		copied := *t
		return "ADD " + s.maybe("COLUMN ") + s.columnDefinition(&copied), nil
	},
	"drop column": func(s *sequence, t *table) (string, tolerate) {
		col := s.columnWhere(t, func(col column) bool { return len(t.columns) > 1 && col.name != t.partitionKey })
		cascade, listable := s.cascade()
		return "DROP " + s.maybe("COLUMN ") + s.maybe("IF EXISTS ") + quote(col.name) + cascade, listable
	},
	"add constraint": func(s *sequence, t *table) (string, tolerate) {
		copied := *t
		return "ADD " + s.tableConstraint(&copied), nil
	},
	"drop constraint": func(s *sequence, t *table) (string, tolerate) {
		con := pick(s, t.constraints)
		cascade, listable := s.cascade()
		return "DROP CONSTRAINT " + s.maybe("IF EXISTS ") + quote(con.name) + cascade, listable
	},
	"use index": func(s *sequence, t *table) (string, tolerate) {
		if t.partitionKey != "" {
			s.Skip("Postgres does not support this")
		}
		usable := filter(t.indexes, func(index index) bool { return index.unique && !index.partial })
		if len(usable) == 0 {
			usable = []index{{name: s.freeName(t.Schema, relationNames)}}
			s.run("CREATE UNIQUE INDEX "+quote(usable[0].name)+" ON "+sql(t.QName)+" "+quoteAll(s.keyColumns(t)), nil)
		}
		kind := "UNIQUE"
		if !t.hasPrimary() {
			kind = s.one("UNIQUE", "PRIMARY KEY")
		}
		return "ADD " + s.constraintName(t) + kind + " USING INDEX " + quote(pick(s, usable).name), nil
	},
	"change type": func(s *sequence, t *table) (string, tolerate) {
		col := s.columnWhere(t, func(col column) bool { return col.name != t.partitionKey && col.value != "generated" })
		switch {
		case isIdentity(col):
			return alterColumn(col, "TYPE "+s.one("bigint", "integer", "smallint"))
		case col.value == "default":
			return alterColumn(col, "TYPE "+s.one("text", "varchar(9)"))
		}
		typ := s.columnType()
		return alterColumn(col, s.one("TYPE ", "SET DATA TYPE ")+typ+" USING NULL::"+typ)
	},
	"set not null": func(s *sequence, t *table) (string, tolerate) {
		return alterColumn(s.columnWhere(t, func(col column) bool { return !col.notNull }), "SET NOT NULL")
	},
	"drop not null": func(s *sequence, t *table) (string, tolerate) {
		return alterColumn(s.columnWhere(t, func(col column) bool {
			inKey := slices.ContainsFunc(t.constraints, func(con constraint) bool {
				return con.kind == "primary key" && slices.Contains(con.columns, col.name)
			})
			return col.notNull && !inKey && !isIdentity(col)
		}), "DROP NOT NULL")
	},
	"set default": func(s *sequence, t *table) (string, tolerate) {
		col := s.columnWhere(t, func(col column) bool { return col.value == "" || col.value == "default" })
		value := s.defaultFor(col.typ)
		if value == "" {
			s.Skip("no default for the type")
		}
		return alterColumn(col, "SET DEFAULT "+value)
	},
	"drop default": func(s *sequence, t *table) (string, tolerate) {
		return alterColumn(s.columnWhere(t, func(col column) bool { return col.value == "default" }), "DROP DEFAULT")
	},
	"add identity": func(s *sequence, t *table) (string, tolerate) {
		return alterColumn(s.columnWhere(t, func(col column) bool {
			return col.value == "" && col.notNull && (col.typ == "integer" || col.typ == "bigint")
		}), "ADD GENERATED "+s.one("ALWAYS", "BY DEFAULT")+" AS IDENTITY")
	},
	"change identity": func(s *sequence, t *table) (string, tolerate) {
		return alterColumn(s.columnWhere(t, isIdentity),
			s.one("DROP IDENTITY", "DROP IDENTITY IF EXISTS", "SET GENERATED ALWAYS", "SET GENERATED BY DEFAULT"))
	},
	"change expression": func(s *sequence, t *table) (string, tolerate) {
		col := s.columnWhere(t, func(col column) bool { return col.value == "generated" })
		return alterColumn(col, s.one("DROP EXPRESSION", "SET EXPRESSION AS ("+s.generated(t)+")"))
	},
}

func (s *sequence) columnWhere(t *table, fits func(column) bool) column {
	return pick(s, filter(t.columns, fits))
}

func isIdentity(col column) bool { return strings.HasPrefix(col.value, "identity") }

func alterColumn(col column, change string) (string, tolerate) {
	return "ALTER " + quote(col.name) + " " + change, nil
}

// alterTable combines the change with others, because Postgres does not run them in the order written.
func (s *sequence) alterTable(first string) {
	t := s.ownTable()
	text, listable := tableChanges[first](s, t)
	for range 2 {
		if !s.sometimes() {
			continue
		}
		next, nextListable := tableChanges[pick(s, slices.Sorted(maps.Keys(tableChanges)))](s, t)
		text += ", " + next
		if listable == nil {
			listable = nextListable
		}
	}
	if t.partitionKey != "" && strings.Contains(text, " DROP NOT NULL") && strings.Contains(text, " SET NOT NULL") {
		s.Skip("Postgres then leaves the partitions different from their parent")
	}
	s.run("ALTER TABLE "+sql(t.QName)+" "+text, listable)
}

func (s *sequence) newName(from []string) catalog.QName {
	schema := pick(s, s.schemas)
	return catalog.QName{Schema: schema, Name: s.freeName(schema, from)}
}

func (s *sequence) createTable() {
	t := &table{QName: s.newName(relationNames)}
	var parts []string
	partitioned := s.sometimes()
	if partitioned {
		t.partitionKey = "a"
		t.columns = []column{{name: "a", typ: "integer"}}
		parts = []string{"a integer"}
	}
	for range pick(s, []int{1, 2, 3, 4}) {
		parts = append(parts, s.columnDefinition(t))
	}
	for range pick(s, []int{0, 1, 2}) {
		parts = append(parts, s.tableConstraint(t))
	}
	stmt := "CREATE TABLE " + s.maybe("IF NOT EXISTS ") + sql(t.QName) + " (" + strings.Join(parts, ", ") + ")"
	if partitioned {
		stmt += " PARTITION BY RANGE (a)"
	}
	s.run(stmt, nil)
}

func (s *sequence) createPartition() {
	parent := s.tableWhere(func(t *table) bool { return t.partitionKey != "" })
	stmt := "CREATE TABLE " + sql(s.newName(relationNames)) + " PARTITION OF " + sql(parent.QName) + " " + s.bound()
	if s.sometimes() {
		stmt += " PARTITION BY RANGE (" + quote(parent.partitionKey) + ")"
	}
	s.run(stmt, nil)
}

func (s *sequence) attachPartition() {
	parent := s.tableWhere(func(t *table) bool {
		return t.partitionKey != "" && !slices.ContainsFunc(t.columns, func(col column) bool { return col.value == "generated" })
	})
	sameColumns := func(t *table) bool {
		return t.parent == "" && t.QName != parent.QName && slices.EqualFunc(t.columns, parent.columns, func(a, b column) bool {
			return a.name == b.name && a.typ == b.typ && a.notNull == b.notNull
		})
	}
	if !slices.ContainsFunc(s.tables, sameColumns) {
		var columns []string
		for _, col := range parent.columns {
			definition := quote(col.name) + " " + col.typ
			if col.notNull {
				definition += " NOT NULL"
			}
			columns = append(columns, definition)
		}
		s.run("CREATE TABLE "+sql(s.newName(relationNames))+" ("+strings.Join(columns, ", ")+")", nil)
		if s.sometimes() {
			return
		}
	}
	child := s.tableWhere(sameColumns)
	var listable tolerate
	hasValue := func(col column) bool { return col.value != "" }
	if len(child.constraints)+len(child.indexes) > 0 ||
		slices.ContainsFunc(child.columns, hasValue) || slices.ContainsFunc(parent.columns, hasValue) {
		listable = ownParts(child.QName)
	}
	s.run("ALTER TABLE "+sql(parent.QName)+" ATTACH PARTITION "+sql(child.QName)+" "+s.bound(), listable)
}

func (s *sequence) detachPartition() {
	child := s.tableWhere(func(t *table) bool { return t.parent != "" })
	parent := s.table(child.parent)
	s.run("ALTER TABLE "+sql(parent.QName)+" DETACH PARTITION "+sql(child.QName), unknownKeys(child.QName))
}

func (s *sequence) renameColumn() {
	t := s.ownTable()
	s.run("ALTER TABLE "+sql(t.QName)+" RENAME "+s.maybe("COLUMN ")+quote(pick(s, t.columns).name)+
		" TO "+quote(s.freeColumn(t)), nil)
}

func (s *sequence) renameConstraint() {
	t := s.tableWhere(func(t *table) bool { return len(t.constraints) > 0 })
	s.run("ALTER TABLE "+sql(t.QName)+" RENAME CONSTRAINT "+quote(pick(s, t.constraints).name)+
		" TO "+quote(s.freeName(t.Schema, relationNames)), nil)
}

func (s *sequence) renameTable() {
	t := pick(s, s.tables)
	s.run("ALTER TABLE "+sql(t.QName)+" RENAME TO "+quote(s.freeName(t.Schema, relationNames)), nil)
}

func (s *sequence) moveTable() {
	t := pick(s, s.tables)
	s.run("ALTER TABLE "+sql(t.QName)+" SET SCHEMA "+quote(pick(s, s.schemas)), nil)
}

func (s *sequence) dropTable() {
	first, second := pick(s, s.tables), pick(s, s.tables)
	names := sql(first.QName)
	if first != second && s.sometimes() {
		names += ", " + sql(second.QName)
	}
	cascade, listable := s.cascade()
	s.run("DROP TABLE "+s.maybe("IF EXISTS ")+names+cascade, listable)
}

func (s *sequence) createIndex() {
	t := s.ownTable()
	unique := s.sometimes()
	element := func() string {
		if unique {
			return quote(pick(s, s.keyColumns(t))) + s.maybe(" DESC")
		}
		col := pick(s, t.columns)
		options := []string{quote(col.name), quote(col.name) + " DESC NULLS LAST", "(" + s.condition(t) + ")"}
		switch col.typ {
		case "integer":
			options = append(options, "("+quote(col.name)+"::numeric)", "abs("+quote(col.name)+")")
		case "text":
			options = append(options, "lower("+quote(col.name)+")", "("+quote(col.name)+" || 'x')")
		}
		return pick(s, options)
	}
	stmt := "CREATE INDEX "
	if unique {
		stmt = "CREATE UNIQUE INDEX "
	}
	if s.sometimes() {
		stmt += s.maybe("IF NOT EXISTS ") + quote(s.freeName(t.Schema, relationNames)) + " "
	}
	stmt += "ON " + sql(t.QName)
	switch {
	case unique && t.partitionKey != "":
		stmt += " " + quoteAll(s.keyColumns(t))
	case !unique && s.sometimes():
		stmt += " USING hash (" + element() + ")"
	default:
		stmt += " (" + element()
		if s.sometimes() {
			stmt += ", " + element()
		}
		stmt += ")"
	}
	if !unique && !strings.Contains(stmt, " USING ") && s.sometimes() {
		stmt += " INCLUDE (" + quote(pick(s, t.columns).name) + ")"
	}
	if s.sometimes() {
		stmt += " WHERE " + s.condition(t)
	}
	s.run(stmt, nil)
}

func (s *sequence) indexNames(ofKeys bool) []catalog.QName {
	var names []catalog.QName
	for _, t := range s.tables {
		for _, index := range t.indexes {
			names = append(names, catalog.QName{Schema: t.Schema, Name: index.name})
		}
		for _, con := range t.constraints {
			if ofKeys && (con.kind == "primary key" || con.kind == "unique") {
				names = append(names, catalog.QName{Schema: t.Schema, Name: con.name})
			}
		}
	}
	return names
}

func (s *sequence) renameIndex() {
	index := pick(s, s.indexNames(true))
	s.run("ALTER INDEX "+sql(index)+" RENAME TO "+quote(s.freeName(index.Schema, relationNames)), nil)
}

func (s *sequence) dropIndex() {
	index := pick(s, s.indexNames(false))
	cascade, listable := s.cascade()
	s.run("DROP INDEX "+s.maybe("IF EXISTS ")+sql(index)+cascade, listable)
}

func (s *sequence) createEnum() {
	var values []string
	for _, value := range enumValues[pick(s, []int{0, 1, 2}):] {
		if len(values) == 0 || s.sometimes() {
			values = append(values, literal(value))
		}
	}
	s.run("CREATE TYPE "+sql(s.newName(typeNames))+" AS ENUM ("+strings.Join(values, ", ")+")", nil)
}

func (s *sequence) alterEnum() {
	t := s.typeOf("enum")
	value := pick(s, t.parts)
	unused := filter(enumValues, func(value string) bool { return !slices.Contains(t.parts, value) })
	switch s.one("add", "add existing", "rename") {
	case "add":
		s.run("ALTER TYPE "+sql(t.QName)+" ADD VALUE "+literal(pick(s, unused))+
			s.one("", " BEFORE "+literal(value), " AFTER "+literal(value)), nil)
	case "add existing":
		s.run("ALTER TYPE "+sql(t.QName)+" ADD VALUE IF NOT EXISTS "+literal(value), nil)
	case "rename":
		s.run("ALTER TYPE "+sql(t.QName)+" RENAME VALUE "+literal(value)+" TO "+literal(pick(s, unused)), oldNameInExpression)
	}
}

func (s *sequence) createDomain() {
	base := s.columnType()
	stmt := "CREATE DOMAIN " + sql(s.newName(typeNames)) + " AS " + base + s.maybe(" NOT NULL")
	if value := s.defaultFor(base); value != "" && s.sometimes() {
		stmt += " DEFAULT " + value
	}
	for range pick(s, []int{0, 1, 2}) {
		stmt += s.one("", " CONSTRAINT "+quote(s.one(relationNames...))) + " CHECK (VALUE IS NOT NULL)"
	}
	s.run(stmt, nil)
}

func (s *sequence) alterDomain() {
	t := s.typeOf("domain")
	alter := "ALTER DOMAIN " + sql(t.QName)
	switch s.one("add check", "drop check", "rename check", "set default", "other") {
	case "add check":
		s.run(alter+" ADD "+s.one("", "CONSTRAINT "+quote(s.one(relationNames...))+" ")+"CHECK (VALUE IS NOT NULL)", nil)
	case "drop check":
		s.run(alter+" DROP CONSTRAINT "+s.maybe("IF EXISTS ")+quote(pick(s, t.parts)), nil)
	case "rename check":
		s.run(alter+" RENAME CONSTRAINT "+quote(pick(s, t.parts))+" TO "+quote(s.one(relationNames...)), nil)
	case "set default":
		value := s.defaultFor(t.base)
		if value == "" {
			s.Skip("no default for the type")
		}
		s.run(alter+" SET DEFAULT "+value, nil)
	case "other":
		s.run(alter+s.one(" SET NOT NULL", " DROP NOT NULL", " DROP DEFAULT"), nil)
	}
}

func (s *sequence) createComposite() {
	var attributes []string
	for _, name := range columnNames[pick(s, []int{0, 1, 2, 3}):][:pick(s, []int{1, 2, 3})] {
		attributes = append(attributes, quote(name)+" "+s.attributeType())
	}
	s.run("CREATE TYPE "+sql(s.newName(typeNames))+" AS ("+strings.Join(attributes, ", ")+")", nil)
}

func (s *sequence) attributeType() string {
	typ := s.columnType()
	if strings.Contains(typ, ",") {
		return "text"
	}
	return typ
}

func (s *sequence) alterComposite() {
	t := s.typeOf("composite")
	alter := "ALTER TYPE " + sql(t.QName)
	unused := filter(columnNames, func(name string) bool { return !slices.Contains(t.parts, name) })
	cascade := s.maybe(" CASCADE")
	switch s.one("add", "drop", "rename", "type") {
	case "add":
		s.run(alter+" ADD ATTRIBUTE "+quote(pick(s, unused))+" "+s.attributeType()+cascade, nil)
	case "drop":
		s.run(alter+" DROP ATTRIBUTE "+s.maybe("IF EXISTS ")+quote(pick(s, t.parts))+cascade, nil)
	case "rename":
		s.run(alter+" RENAME ATTRIBUTE "+quote(pick(s, t.parts))+" TO "+quote(pick(s, unused))+cascade, oldNameInExpression)
	case "type":
		s.run(alter+" ALTER ATTRIBUTE "+quote(pick(s, t.parts))+" TYPE "+s.attributeType()+cascade, nil)
	}
}

func (s *sequence) renameType() {
	t := pick(s, s.types)
	kind := "TYPE "
	if t.kind == "domain" {
		kind = "DOMAIN "
	}
	if s.sometimes() {
		s.run("ALTER "+kind+sql(t.QName)+" RENAME TO "+quote(s.freeName(t.Schema, typeNames)), oldNameInExpression)
		return
	}
	schema := pick(s, s.schemas)
	s.run("ALTER "+kind+sql(t.QName)+" SET SCHEMA "+quote(schema), oldNameInExpression)
}

func (s *sequence) dropType() {
	t := pick(s, s.types)
	cascade, listable := s.cascade()
	s.run("DROP TYPE "+s.maybe("IF EXISTS ")+sql(t.QName)+cascade, listable)
}

func (s *sequence) freeSchema() string {
	return pick(s, filter([]string{"s", "s2", "t"}, func(name string) bool { return !slices.Contains(s.schemas, name) }))
}

// Postgres puts a name without a schema in public.
func (s *sequence) otherSchema() string {
	return pick(s, filter(s.schemas, func(name string) bool { return name != "public" }))
}

func (s *sequence) createSchema() {
	s.run("CREATE SCHEMA "+s.freeSchema(), nil)
}

func (s *sequence) renameSchema() {
	s.run("ALTER SCHEMA "+s.otherSchema()+" RENAME TO "+s.freeSchema(), oldNameInExpression)
}

func (s *sequence) dropSchema() {
	schema := s.otherSchema()
	cascade, listable := s.cascade()
	s.run("DROP SCHEMA "+schema+cascade, listable)
}

func (s *sequence) repeat() {
	t := s.ownTable()
	free := catalog.QName{Schema: t.Schema, Name: s.freeName(t.Schema, relationNames)}
	alter := "ALTER TABLE " + sql(t.QName)
	options := []string{
		"CREATE TABLE IF NOT EXISTS " + sql(t.QName) + " (other integer)",
		"DROP TABLE IF EXISTS " + sql(free),
		"DROP TYPE IF EXISTS " + sql(free),
		"ALTER TABLE IF EXISTS " + sql(free) + " ADD COLUMN a integer",
		"CREATE INDEX IF NOT EXISTS " + quote(t.Name) + " ON " + sql(t.QName) + " (" + quote(pick(s, t.columns).name) + ")",
		alter + " DROP CONSTRAINT IF EXISTS " + quote(free.Name),
		alter + " DROP COLUMN IF EXISTS " + quote(s.freeColumn(t)),
		alter + " ADD COLUMN IF NOT EXISTS " + quote(pick(s, t.columns).name) + " text UNIQUE",
	}
	if !slices.ContainsFunc(s.tables, func(other *table) bool { return other.Schema == t.Schema && other.parent != "" }) {
		// Postgres names the indexes of a partition, and this could be one of them.
		options = append(options, "DROP INDEX IF EXISTS "+sql(free))
	}
	s.run(pick(s, options), nil)
}

func (s *sequence) actions() map[string]func() {
	actions := map[string]func(){
		"create table":      s.createTable,
		"create partition":  s.createPartition,
		"attach partition":  s.attachPartition,
		"detach partition":  s.detachPartition,
		"rename column":     s.renameColumn,
		"rename constraint": s.renameConstraint,
		"rename table":      s.renameTable,
		"move table":        s.moveTable,
		"drop table":        s.dropTable,
		"create index":      s.createIndex,
		"rename index":      s.renameIndex,
		"drop index":        s.dropIndex,
		"create enum":       s.createEnum,
		"alter enum":        s.alterEnum,
		"create domain":     s.createDomain,
		"alter domain":      s.alterDomain,
		"create composite":  s.createComposite,
		"alter composite":   s.alterComposite,
		"rename type":       s.renameType,
		"drop type":         s.dropType,
		"create schema":     s.createSchema,
		"rename schema":     s.renameSchema,
		"drop schema":       s.dropSchema,
		"repeat":            s.repeat,
	}
	for name := range tableChanges {
		actions[name] = func() { s.alterTable(name) }
	}
	return actions
}
