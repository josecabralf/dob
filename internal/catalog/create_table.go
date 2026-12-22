package catalog

import (
	"github.com/josecabralf/dob/internal/lexer"
)

// Definitions hold the names that a statement uses. The catalog resolves them.

type tableDef struct {
	name         QName
	comment      string
	partial      bool
	columns      []columnDef
	constraints  []constraintDef
	strategy     string // of partitioning
	partitionKey []lexer.Token
	listed       []Unmodelled
}

type columnDef struct {
	name         string
	comment      string
	typ          TypeRef
	notNull      bool
	defaultValue []lexer.Token
	identity     Identity
	generated    []lexer.Token
	constraints  []constraintDef
	listed       []Unmodelled
}

type constraintDef struct {
	kind               ConstraintKind
	name               string
	comment            string
	columns            []string
	ofColumn           bool   // it is part of a column definition
	index              string // the index that becomes the key
	include            []string
	refTable           QName
	refColumns         []string
	onDelete, onUpdate string
	check              []lexer.Token
	listed             []Unmodelled // clauses without a place in the output
	source             Unmodelled   // the entry that lists the whole constraint
}

// tableConstraints are the words that start a constraint, not a column, in CREATE TABLE.
var tableConstraints = []string{
	"constraint", "primary key", "unique", "check", "foreign key", "exclude (", "exclude using",
}

// listedClauses change what a constraint accepts but have no place in the output.
var listedClauses = []string{
	"nulls not distinct",
	"deferrable initially deferred",
	"deferrable initially immediate",
	"deferrable",
	"initially deferred",
	"not valid",
	"not enforced",
	"no inherit",
	"match full",
	"match partial",
}

// defaultClauses say what Postgres does without them.
var defaultClauses = []string{"nulls distinct", "not deferrable", "initially immediate", "enforced", "match simple"}

// afterDefault are the words that can follow the expression of a DEFAULT.
var afterDefault = []string{
	"constraint", "not", "null", "check", "default", "generated", "unique", "primary", "references",
	"deferrable", "initially", "collate",
}

func createTable(c *Catalog, p *parser) error {
	ifNotExists := p.accept("if not exists")
	name, err := p.qname()
	if err != nil {
		return err
	}
	if name.Schema == "pg_temp" {
		c.Unmodelled = append(c.Unmodelled, p.statement("temporary table", name))
		return nil
	}
	if ifNotExists && c.hasRelation(name) {
		return nil
	}
	if ifNotExists && c.isListed(name) {
		// Nothing here knows whether the listed relation still exists.
		return errNotModelled
	}
	if p.accept("partition of") {
		return createPartition(c, p, name)
	}
	return c.addTable(p.table(name))
}

// table reads a table definition. It lists the parts that it cannot read and goes on after them.
func (p *parser) table(name QName) tableDef {
	def := tableDef{name: name}
	open := p.pos
	if p.accept("(") {
		for !p.accept(")") && !p.done() {
			p.tableElement(&def)
			p.accept(",")
		}
	}
	def.comment = p.outerComment(open)
	for !p.done() {
		switch {
		case p.at("partition by"):
			entry := p.entry(excerpt(p.tokens[p.pos:]))
			strategy, key, err := p.partitionBy()
			if err != nil {
				def.listed = append(def.listed, entry)
				return def
			}
			def.strategy = strategy
			def.partitionKey = key
		case p.accept("without oids"), p.storage("using", "tablespace"):
		default:
			// OF, INHERITS, and AS add columns.
			def.partial = true
			def.listed = append(def.listed, p.entry(excerpt(p.tokens[p.pos:])))
			return def
		}
	}
	return def
}

func (p *parser) tableElement(def *tableDef) {
	start := p.pos
	if p.atAny(tableConstraints...) {
		con, err := p.constraint("")
		if err == nil && p.atElementEnd() {
			con.comment = p.comment(start)
			def.constraints = append(def.constraints, con)
			return
		}
		p.pos = start
		def.listed = append(def.listed, p.unreadConstraint())
		return
	}
	if !p.at("like") {
		col, err := p.column()
		if err == nil && p.atElementEnd() {
			col.comment = p.comment(start)
			def.columns = append(def.columns, col)
			def.constraints = append(def.constraints, col.constraints...)
			return
		}
		p.pos = start
	}
	def.listed = append(def.listed, p.unread())
	def.partial = true
}

// unread moves past the rest of a list element and returns the entry for it.
func (p *parser) unread() Unmodelled {
	start := p.pos
	entry := p.entry("")
	p.skip()
	p.until()
	entry.Object = excerpt(p.tokens[start:p.pos])
	return entry
}

// unreadConstraint is unread for a constraint. Its name is "" if Postgres generates one.
func (p *parser) unreadConstraint() Unmodelled {
	name := ""
	if p.at("constraint") && p.pos+1 < len(p.tokens) {
		name = p.tokens[p.pos+1].Text
	}
	entry := p.unread()
	entry.Kind = "constraint"
	entry.Name.Name = name
	return entry
}

func (p *parser) atElementEnd() bool {
	return p.done() || p.at(",") || p.at(")")
}

func (p *parser) partitionBy() (strategy string, key []lexer.Token, err error) {
	if err := p.expect("partition by"); err != nil {
		return "", nil, err
	}
	if strategy, err = p.name(); err != nil {
		return "", nil, err
	}
	key, err = p.group()
	return strategy, key, err
}

func createPartition(c *Catalog, p *parser, name QName) error {
	parentName, err := p.qname()
	if err != nil {
		return err
	}
	parent, err := c.table(parentName)
	if err != nil {
		return err
	}
	t := &Table{QName: name, Comment: commentsOn(p.tokens), Parent: parent}
	var own []Unmodelled
	if p.at("(") {
		start := p.pos
		entry := p.entry("")
		if _, err := p.group(); err != nil {
			return err
		}
		entry.Object = excerpt(p.tokens[start:p.pos])
		own = append(own, entry)
	}
	bound, err := p.bound()
	if err != nil {
		return err
	}
	t.Bound = &Expr{tokens: bound}
	if p.at("partition by") {
		strategy, key, err := p.partitionBy()
		if err != nil {
			return err
		}
		t.Partition = &Partition{Strategy: strategy, Key: newExpr(key, t)}
	}
	for p.storage("using", "tablespace") {
	}
	if !p.done() {
		return errNotModelled
	}
	if err := c.claim(name); err != nil {
		return err
	}
	c.Tables = append(c.Tables, t)
	c.list(t, own...)
	return nil
}

// bound reads which rows a partition holds, without FOR VALUES.
func (p *parser) bound() ([]lexer.Token, error) {
	start := p.pos
	if p.accept("default") {
		return p.tokens[start:p.pos], nil
	}
	if err := p.expect("for values"); err != nil {
		return nil, err
	}
	start = p.pos
	from := p.accept("from")
	if !from && !p.accept("in") && !p.accept("with") {
		return nil, errNotModelled
	}
	if _, err := p.group(); err != nil {
		return nil, err
	}
	if from {
		if err := p.expect("to"); err != nil {
			return nil, err
		}
		if _, err := p.group(); err != nil {
			return nil, err
		}
	}
	return p.tokens[start:p.pos], nil
}

func (p *parser) column() (columnDef, error) {
	name, err := p.name()
	if err != nil {
		return columnDef{}, err
	}
	typ, err := p.typ()
	if err != nil {
		return columnDef{}, err
	}
	def := columnDef{name: name, typ: typ}
	if integer, ok := serialTypes[typ.Name.Name]; ok && typ.Name.Schema == "public" {
		def.typ.Name = QName{"pg_catalog", integer}
		def.identity = Serial
	}
	for !p.atElementEnd() {
		if err := p.columnOption(&def); err != nil {
			return columnDef{}, err
		}
	}
	def.notNull = def.notNull || def.identity != ""
	return def, nil
}

func (p *parser) columnOption(def *columnDef) error {
	list := func(entry Unmodelled, start int) {
		entry.Object = excerpt(p.tokens[start:p.pos])
		def.listed = append(def.listed, entry)
	}
	start := p.pos
	entry := p.entry("")
	if p.accept("constraint") {
		if _, err := p.name(); err != nil {
			return err
		}
		if !p.atAny("not null", "null", "default", "generated") {
			p.pos = start
		}
	}
	switch {
	case p.accept("not null"):
		def.notNull = true
	case p.accept("null"):
	case p.accept("default"):
		def.defaultValue = p.until(afterDefault...)
		if len(def.defaultValue) == 0 {
			return errNotModelled
		}
	case p.accept("generated always as identity"):
		def.identity = IdentityAlways
	case p.accept("generated by default as identity"):
		def.identity = IdentityByDefault
	case def.identity != "" && p.at("("):
		if _, err := p.group(); err != nil {
			return err
		}
		list(entry, start)
	case p.accept("generated always as"):
		expr, err := p.group()
		if err != nil {
			return err
		}
		def.generated = expr
		p.acceptAny("stored", "virtual")
	case p.accept("collate"):
		if _, err := p.path(); err != nil {
			return err
		}
		list(entry, start)
	case p.accept("storage"), p.accept("compression"):
		p.skip()
	default:
		con, err := p.constraint(def.name)
		if err != nil {
			return err
		}
		def.constraints = append(def.constraints, con)
	}
	return nil
}

// constraint reads a constraint of a table, or of one column if column is not "".
func (p *parser) constraint(column string) (constraintDef, error) {
	start := p.pos
	def := constraintDef{source: p.entry(""), ofColumn: column != ""}
	fail := func(err error) (constraintDef, error) { return constraintDef{}, err }
	var err error
	if p.accept("constraint") {
		if def.name, err = p.name(); err != nil {
			return fail(err)
		}
	}
	switch {
	case p.accept("primary key"):
		def.kind = Primary
	case p.accept("unique"):
		def.kind = Unique
		p.constraintClause(&def)
	case p.accept("check"):
		def.kind = Check
		if def.check, err = p.group(); err != nil {
			return fail(err)
		}
	case column == "" && p.accept("foreign key"), column != "" && p.at("references"):
		def.kind = Foreign
	default:
		return fail(errNotModelled)
	}
	switch {
	case def.kind == Check:
	case column != "":
		def.columns = []string{column}
	case p.accept("using index"):
		if def.index, err = p.name(); err != nil {
			return fail(err)
		}
	default:
		if def.columns, err = p.names(); err != nil {
			return fail(err)
		}
	}
	if def.kind == Foreign {
		if err := p.references(&def); err != nil {
			return fail(err)
		}
	}
	if p.at("include") {
		entry := p.entry("")
		from := p.pos
		p.accept("include")
		if def.include, err = p.names(); err != nil {
			return fail(err)
		}
		entry.Object = excerpt(p.tokens[from:p.pos])
		def.listed = append(def.listed, entry)
	}
	for p.constraintClause(&def) || p.storage("using index tablespace") {
	}
	def.source.Object = excerpt(p.tokens[start:p.pos])
	return def, nil
}

// constraintClause moves past one clause that dob lists or that only states the default.
func (p *parser) constraintClause(def *constraintDef) bool {
	entry := p.entry("")
	if clause := p.acceptAny(listedClauses...); clause != "" {
		entry.Object = clause
		def.listed = append(def.listed, entry)
		return true
	}
	return p.acceptAny(defaultClauses...) != ""
}

func (p *parser) references(def *constraintDef) error {
	if err := p.expect("references"); err != nil {
		return err
	}
	var err error
	if def.refTable, err = p.qname(); err != nil {
		return err
	}
	if p.at("(") {
		if def.refColumns, err = p.names(); err != nil {
			return err
		}
	}
	for {
		entry := p.entry("")
		start := p.pos
		var action *string
		switch {
		case p.accept("on delete"):
			action = &def.onDelete
		case p.accept("on update"):
			action = &def.onUpdate
		case p.constraintClause(def):
			continue
		default:
			return nil
		}
		*action = p.acceptAny("cascade", "restrict", "set null", "set default", "no action")
		switch *action {
		case "":
			return errNotModelled
		case "no action":
			*action = ""
		}
		if p.at("(") {
			if _, err := p.group(); err != nil {
				return err
			}
			entry.Object = excerpt(p.tokens[start:p.pos])
			def.listed = append(def.listed, entry)
		}
	}
}
