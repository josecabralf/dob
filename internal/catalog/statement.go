package catalog

import (
	"errors"
	"slices"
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
	words    string
	relation bool   // it shares its names with tables
	owner    string // word before the table that it belongs to
}{
	{words: "view", relation: true},
	{words: "materialized view", relation: true},
	{words: "foreign table", relation: true},
	{words: "table", relation: true}, // temporary only, the others have a handler
	{words: "sequence", relation: true},
	{words: "function"},
	{words: "procedure"},
	{words: "aggregate"},
	{words: "trigger", owner: "on"},
	{words: "policy", owner: "on"},
	{words: "rule", owner: "to"},
}

func applyStatement(c *Catalog, p *parser) error {
	for _, s := range statements {
		if p.accept(s.words) {
			return s.apply(c, p)
		}
	}
	return errNotModelled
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
	entry := Unmodelled{Object: excerpt(p.tokens), File: p.file, Line: p.tokens[0].Line}
	p.accept("into")
	temporary := p.acceptAny("temporary", "temp") != ""
	p.accept("unlogged")
	p.accept("table")
	name, err := p.qname()
	if err != nil {
		return err
	}
	if temporary {
		entry.Name = QName{"pg_temp", name.Name}
		c.Unmodelled = append(c.Unmodelled, entry)
		return nil
	}
	return c.addTable(tableDef{name: name, partial: true, listed: []Unmodelled{entry}})
}

func createSchema(_ *Catalog, p *parser) error {
	p.accept("if not exists")
	if !p.at("authorization") {
		if _, err := p.name(); err != nil {
			return err
		}
	}
	if p.accept("authorization") {
		p.pos++
	}
	// What follows is CREATE statements for objects in the schema.
	if !p.done() {
		return errNotModelled
	}
	return nil
}

// createListed adds an entry for an object that the catalog leaves out.
func createListed(c *Catalog, p *parser) error {
	entry := Unmodelled{File: p.file, Line: p.tokens[0].Line}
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
		entry.Object = kind.words + " " + name.String()
		if temporary {
			name.Schema = "pg_temp"
			entry.Object = "temporary " + kind.words + " " + name.String()
		}
		if ifNotExists && c.isListed(name) {
			return nil
		}
		if kind.relation {
			entry.Name = name
		}
		if kind.owner != "" {
			owner, err := p.owner(kind.owner)
			if err != nil {
				return err
			}
			entry.Table = c.findTable(owner)
			if entry.Table == nil {
				entry.Object += " on " + owner.String()
			}
		}
		if replace {
			c.removeListed(entry)
		}
		c.Unmodelled = append(c.Unmodelled, entry)
		return nil
	}
	return errNotModelled
}
