package catalog

import (
	"errors"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type indexDef struct {
	name       string
	comment    string
	unique     bool
	table      QName
	method     string
	definition []lexer.Token
	keys       []indexKey
	where      []lexer.Token
}

type indexKey struct {
	column   string // "" for an expression
	from, to int    // where the column or expression is in the definition
	included bool
}

func createIndex(c *Catalog, p *parser) error {
	return addIndex(c, p, false)
}

func createUniqueIndex(c *Catalog, p *parser) error {
	return addIndex(c, p, true)
}

func addIndex(c *Catalog, p *parser, unique bool) error {
	p.accept("concurrently")
	ifNotExists := p.accept("if not exists")
	def, err := p.index()
	if err != nil {
		return err
	}
	def.unique = unique
	def.comment = commentsOn(p.tokens)
	t, err := c.table(def.table)
	listed := errors.Is(err, errNotModelled)
	if listed {
		t = &Table{QName: def.table}
	} else if err != nil {
		return err
	}
	entry := p.statement("index", QName{t.Schema, def.name})
	if def.name == "" {
		def.name = c.indexName(t, def)
		entry.Name.Name = def.name
		entry.Object = "index " + excerpt(def.definition)
	}
	if ifNotExists && c.hasRelation(entry.Name) {
		return nil
	}
	if ifNotExists && c.isListed(entry.Name) {
		return errNotModelled
	}
	if err := c.claim(entry.Name); err != nil {
		return err
	}
	if listed {
		entry.On = c.listedName(def.table)
		entry.Object = excerpt(p.tokens)
		c.Unmodelled = append(c.Unmodelled, entry)
		return nil
	}
	if t.Parent == nil {
		err = c.addIndex(t, def)
	}
	if t.Parent != nil || errors.Is(err, errNotModelled) {
		c.list(t, entry)
		return nil
	}
	return err
}

func (p *parser) index() (indexDef, error) {
	var def indexDef
	fail := func(err error) (indexDef, error) { return indexDef{}, err }
	var err error
	if !p.at("on") {
		if def.name, err = p.name(); err != nil {
			return fail(err)
		}
	}
	if err := p.expect("on"); err != nil {
		return fail(err)
	}
	p.accept("only")
	if def.table, err = p.qname(); err != nil {
		return fail(err)
	}
	def.method = "btree"
	if p.accept("using") {
		if def.method, err = p.name(); err != nil {
			return fail(err)
		}
	}
	start := p.pos
	if err := p.indexKeys(&def, start, false); err != nil {
		return fail(err)
	}
	if p.accept("include") {
		if err := p.indexKeys(&def, start, true); err != nil {
			return fail(err)
		}
	}
	p.acceptAny("nulls not distinct", "nulls distinct")
	def.definition = p.tokens[start:p.pos]
	for p.storage("tablespace") {
	}
	if p.accept("where") {
		def.where = p.tokens[p.pos:]
		p.pos = len(p.tokens)
	}
	if !p.done() {
		return fail(errNotModelled)
	}
	return def, nil
}

// indexKeys reads a list of index columns. The definition starts at the token start.
func (p *parser) indexKeys(def *indexDef, start int, included bool) error {
	if err := p.expect("("); err != nil {
		return err
	}
	for {
		key := indexKey{from: p.pos - start, included: included}
		if !p.at("(") && !p.accept("cast") {
			path, err := p.path()
			if err != nil {
				return err
			}
			if !p.at("(") {
				key.column = path[len(path)-1]
			}
		}
		if key.column == "" {
			if _, err := p.group(); err != nil {
				return err
			}
		}
		key.to = p.pos - start
		def.keys = append(def.keys, key)
		p.until() // operator class, sort order, and other options
		if p.accept(")") {
			return nil
		}
		if err := p.expect(","); err != nil {
			return err
		}
	}
}

// catalogTypeNames are the names in pg_type of the types that SQL calls something else.
var catalogTypeNames = map[string]string{
	"integer": "int4", "bigint": "int8", "smallint": "int2", "boolean": "bool",
	"real": "float4", "double precision": "float8", "char": "bpchar",
}

// expressionName returns the name that Postgres gives an index column that is an expression.
//
// It knows columns, calls, casts, and AT TIME ZONE. For other expressions, such as CASE,
// Postgres can choose another name.
func expressionName(tokens []lexer.Token) string {
	name, _ := figureName(tokens)
	if name == "" {
		return "expr"
	}
	return name
}

// figureName returns the name of the column, function, or type that an expression ends in.
// A type gives a weak name, which a column or function inside the cast overrides.
func figureName(tokens []lexer.Token) (name string, strong bool) {
	if len(tokens) == 0 {
		return "", false
	}
	p := &parser{tokens: tokens}
	castTo := func() bool {
		ref, err := p.typ()
		if err != nil {
			return false
		}
		if !strong {
			name, _, _ = strings.Cut(ref.Name.Name, " ")
			if internal, ok := catalogTypeNames[ref.Name.Name]; ok {
				name = internal
			}
		}
		return true
	}
	switch {
	case p.at("("):
		inside, err := p.group()
		if err != nil {
			return "", false
		}
		name, strong = figureName(inside)
	case p.accept("cast ("):
		name, strong = figureName(p.until("as"))
		if !p.accept("as") || !castTo() || !p.accept(")") {
			return "", false
		}
	case p.tokens[0].IsName():
		path, err := p.path()
		if err != nil {
			return "", false
		}
		name, strong = path[len(path)-1], true
		if p.at("(") {
			if _, err := p.group(); err != nil {
				return "", false
			}
			if name == "trim" {
				name = "btrim"
			}
		}
	default:
		p.pos++
	}
	for !p.done() {
		switch {
		case p.accept("::"):
			if !castTo() {
				return "", false
			}
		case p.accept("at time zone"):
			p.skip()
			name, strong = "timezone", true
		default:
			return "", false
		}
	}
	return name, strong
}
