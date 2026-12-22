package catalog

import (
	"errors"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// statements maps the words that a statement starts with to its handler. The first match counts.
// A statement without an entry is listed.
var statements = []struct {
	words string
	apply func(*Catalog, *parser) error
}{
	{"create table", createTable},
	{"create unlogged table", createTable},
	{"create index", createIndex},
	{"create unique index", createUniqueIndex},
	{"create type", createType},
	{"create domain", createDomain},
	{"create schema", createSchema},
	{"create extension", ignore},
	{"create", createListed},
	{"alter table", alterTable},
	{"alter index", alterIndex},
	{"alter type", alterType},
	{"alter domain", alterType},
	{"alter schema", alterSchema},
	{"alter view", alterRelation},
	{"alter materialized view", alterRelation},
	{"alter foreign table", alterRelation},
	{"alter sequence", alterRelation},
	{"drop table", dropTable},
	{"drop index", dropIndex},
	{"drop type", dropType},
	{"drop domain", dropType},
	{"drop schema", dropSchema},
	{"drop", dropListed},
	{"comment on", commentOn},
	{"select", query},
	{"with", query},
	{"insert", ignore},
	{"update", ignore},
	{"delete", ignore},
	{"grant", ignore},
	{"revoke", ignore},
	{"set", setting},
	{"reset", setting},
	{"begin", ignore},
	{"start transaction", ignore},
	{"commit", ignore},
	{"end", ignore},
	{"savepoint", ignore},
	{"release", ignore},
}

// listedKinds are the objects that CREATE can name but the catalog leaves out.
var listedKinds = []struct {
	words string
	owner string // word before the table that it belongs to
}{
	{words: "view"},
	{words: "materialized view"},
	{words: "foreign table"},
	{words: "table"}, // temporary only, the others have a handler
	{words: "sequence"},
	{words: "function"},
	{words: "procedure"},
	{words: "aggregate"},
	{words: "trigger", owner: "on"},
	{words: "policy", owner: "on"},
	{words: "rule", owner: "to"},
}

func applyStatement(c *Catalog, p *parser) error {
	if p.at("alter") && changesOwner(p.tokens) {
		return nil
	}
	for _, s := range statements {
		if p.accept(s.words) {
			return s.apply(c, p)
		}
	}
	return errNotModelled
}

// changesOwner tells whether the only effect of an ALTER is another owner. The object does not
// matter: pg_dump also writes ALTER TABLE for sequences that no statement creates by name.
func changesOwner(stmt []lexer.Token) bool {
	p := &parser{tokens: stmt}
	before := p.until("owner to")
	isRename := slices.ContainsFunc(before, func(t lexer.Token) bool { return t.Is("rename") })
	return !isRename && p.accept("owner to") && p.pos == len(stmt)-1
}

func ignore(*Catalog, *parser) error {
	return nil
}

func setting(_ *Catalog, p *parser) error {
	p.acceptAny("session", "local")
	// SET SCHEMA is another spelling of SET search_path.
	if p.at("search_path") || p.at("schema") {
		return errSearchPath
	}
	return nil
}

var errSearchPath = errors.New("a change of search_path is not supported, because it decides the schema of every later name")

// query handles SELECT and WITH, which can create a table with INTO or change search_path.
func query(c *Catalog, p *parser) error {
	verb := p.tokens[0]
	depth := 0
	for ; !p.done(); p.pos++ {
		t := p.tokens[p.pos]
		switch {
		case t.Is("("):
			depth++
		case t.Is(")"):
			depth--
		case t.Is("set_config"):
			setsPath := p.pos+4 < len(p.tokens) && p.tokens[p.pos+2].Raw == "'search_path'"
			// pg_dump clears the setting so that every name has its schema.
			if setsPath && p.tokens[p.pos+4].Raw != "''" {
				return errSearchPath
			}
		case depth > 0:
		case verb.Is("with") && slices.ContainsFunc([]string{"select", "insert", "update", "delete", "merge"}, t.Is):
			verb = t
		case verb.Is("select") && t.Is("into"):
			return selectInto(c, p)
		}
	}
	return nil
}

func selectInto(c *Catalog, p *parser) error {
	entry := p.statement("", QName{})
	entry.Object = excerpt(p.tokens)
	p.accept("into")
	temporary := p.acceptAny("temporary", "temp") != ""
	p.accept("unlogged")
	p.accept("table")
	name, err := p.qname()
	if err != nil {
		return err
	}
	if temporary {
		entry.Kind = "temporary table"
		entry.Name = QName{"pg_temp", name.Name}
		c.Unmodelled = append(c.Unmodelled, entry)
		return nil
	}
	return c.addTable(tableDef{name: name, comment: p.tokens[0].Above, partial: true, listed: []Unmodelled{entry}})
}

func createSchema(_ *Catalog, p *parser) error {
	p.accept("if not exists")
	if !p.at("authorization") {
		if _, err := p.name(); err != nil {
			return err
		}
	}
	if p.accept("authorization") {
		p.skip()
	}
	// What follows is CREATE statements for objects in the schema.
	if !p.done() {
		return errNotModelled
	}
	return nil
}

// createListed adds an entry for an object that the catalog leaves out.
func createListed(c *Catalog, p *parser) error {
	replace := p.accept("or replace")
	p.acceptAny("global", "local")
	temporary := p.acceptAny("temporary", "temp") != ""
	p.acceptAny("recursive", "constraint", "unlogged")
	for _, kind := range listedKinds {
		if !p.accept(kind.words) {
			continue
		}
		ifNotExists := p.accept("if not exists")
		name, err := p.qname()
		if err != nil {
			return err
		}
		entry := p.statement(kind.words, name)
		if temporary {
			entry.Kind = "temporary " + kind.words
			entry.Name.Schema = "pg_temp"
		}
		if ifNotExists && c.isListed(entry.Name) {
			return nil
		}
		if kind.owner != "" {
			owner, err := p.owner(kind.owner)
			if err != nil {
				return err
			}
			entry = c.owned(entry, owner)
		}
		if replace {
			c.removeListed(entry)
		}
		c.Unmodelled = append(c.Unmodelled, entry)
		return nil
	}
	return errNotModelled
}

func commentOn(c *Catalog, p *parser) error {
	kind := p.acceptAny("table", "column", "type", "domain", "view", "materialized view", "foreign table", "sequence")
	if kind == "" {
		return errNotModelled
	}
	path, err := p.path()
	if err != nil {
		return err
	}
	if err := p.expect("is"); err != nil {
		return err
	}
	text := ""
	if !p.accept("null") {
		if text, err = p.text(); err != nil {
			return err
		}
		text = strings.Join(strings.Fields(text), " ")
	}
	if !p.done() {
		return errNotModelled
	}
	column := ""
	if kind == "column" {
		if len(path) == 1 {
			return errNotModelled
		}
		column = path[len(path)-1]
		path = path[:len(path)-1]
	}
	name := qualified(path)
	if c.isListed(c.listedName(name)) {
		return nil
	}
	if t := c.findType(name); t != nil && kind != "column" {
		t.Comment = text
		return nil
	}
	if kind != "table" && kind != "column" || c.findType(name) != nil {
		return errNotModelled
	}
	t, err := c.table(name)
	if err != nil {
		return err
	}
	if kind == "table" {
		t.Comment = text
		return nil
	}
	if t.Parent != nil {
		// A partition shares its columns with its parent, but not their comments.
		return errNotModelled
	}
	columns, err := t.columns([]string{column})
	if err != nil {
		return err
	}
	columns[0].Comment = text
	return nil
}
