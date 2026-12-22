package catalog

import (
	"errors"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

var domainOptions = []string{"constraint", "not null", "null", "check", "default", "collate"}

func createType(c *Catalog, p *parser) error {
	name, err := p.qname()
	if err != nil {
		return err
	}
	if c.findType(name) != nil {
		return existsError(name)
	}
	t := &Type{QName: name}
	switch {
	case p.accept("as enum"):
		t.Kind = Enum
		t.Values, err = p.enumValues()
	case p.accept("as ("):
		t.Kind = Composite
		err = p.fields(c, t)
	default:
		err = errNotModelled
	}
	if err == nil && !p.done() {
		err = errNotModelled
	}
	if errors.Is(err, errNotModelled) {
		c.Unmodelled = append(c.Unmodelled, Unmodelled{
			Object: "type " + name.String(), Name: name, File: p.file, Line: p.tokens[0].Line,
		})
		return nil
	}
	c.Types = append(c.Types, t)
	return nil
}

func (p *parser) enumValues() ([]string, error) {
	inside, err := p.group()
	if err != nil {
		return nil, err
	}
	var values []string
	for i, t := range inside {
		if i%2 == 1 && t.Is(",") {
			continue
		}
		if i%2 == 1 || t.Kind != lexer.String || t.Raw[0] != '\'' {
			return nil, errNotModelled
		}
		values = append(values, strings.ReplaceAll(t.Raw[1:len(t.Raw)-1], "''", "'"))
	}
	return values, nil
}

func (p *parser) fields(c *Catalog, t *Type) error {
	for !p.accept(")") {
		name, err := p.name()
		if err != nil {
			return err
		}
		typ, err := p.typ()
		if err != nil {
			return err
		}
		t.Fields = append(t.Fields, &Column{Name: name, Type: c.resolve(typ)})
		if !p.accept(",") && !p.at(")") {
			return errNotModelled
		}
	}
	return nil
}

func createDomain(c *Catalog, p *parser) error {
	name, err := p.qname()
	if err != nil {
		return err
	}
	if c.findType(name) != nil {
		return existsError(name)
	}
	t := &Type{QName: name, Kind: Domain}
	entry := Unmodelled{Object: "domain " + name.String(), Name: name, File: p.file, Line: p.tokens[0].Line}
	p.accept("as")
	base, err := p.typ()
	if err != nil {
		c.Unmodelled = append(c.Unmodelled, entry)
		return nil
	}
	t.Base = c.resolve(base)
	c.Types = append(c.Types, t)
	for !p.done() {
		start := p.pos
		clause := p.entry("")
		if err := p.domainOption(c, t); err != nil {
			p.pos = start + 1
			p.until(domainOptions...)
			clause.Object = "domain " + name.String() + ": " + excerpt(p.tokens[start:p.pos])
			c.Unmodelled = append(c.Unmodelled, clause)
		}
	}
	return nil
}

func (p *parser) domainOption(c *Catalog, t *Type) error {
	conName := ""
	var err error
	if p.accept("constraint") {
		if conName, err = p.name(); err != nil {
			return err
		}
	}
	switch {
	case p.accept("not null"):
		t.NotNull = true
	case p.accept("null"):
	case p.accept("default"):
		t.Default = &Expr{tokens: p.until(afterDefault...)}
	case p.accept("check"):
		tokens, err := p.group()
		if err != nil {
			return err
		}
		if conName == "" {
			conName = freeName(t.Name, "", "check", func(name string) bool {
				return c.hasConstraint(QName{t.Schema, name})
			})
		}
		t.Checks = append(t.Checks, &Constraint{Kind: Check, Name: conName, Check: &Expr{tokens: tokens}})
	default:
		return errNotModelled
	}
	return nil
}
