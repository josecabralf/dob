package catalog

import "errors"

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
	open := 0
	switch {
	case p.accept("as enum ("):
		open = p.pos - 1
		t.Kind = Enum
		err = p.enumValues(t)
	case p.accept("as ("):
		open = p.pos - 1
		t.Kind = Composite
		err = p.fields(c, t)
	default:
		err = errNotModelled
	}
	if err == nil && !p.done() {
		err = errNotModelled
	}
	if errors.Is(err, errNotModelled) {
		c.Unmodelled = append(c.Unmodelled, p.statement("type", name))
		return nil
	}
	t.Comment = p.outerComment(open)
	c.Types = append(c.Types, t)
	return nil
}

func (p *parser) enumValues(t *Type) error {
	t.ValueComments = map[string]string{}
	for !p.accept(")") {
		start := p.pos
		value, err := p.text()
		if err != nil {
			return err
		}
		t.Values = append(t.Values, value)
		if comment := p.elementComment(start); comment != "" {
			t.ValueComments[value] = comment
		}
		if !p.accept(",") && !p.at(")") {
			return errNotModelled
		}
	}
	return nil
}

func (p *parser) fields(c *Catalog, t *Type) error {
	for !p.accept(")") {
		start := p.pos
		name, err := p.name()
		if err != nil {
			return err
		}
		typ, err := p.typ()
		if err != nil {
			return err
		}
		t.Fields = append(t.Fields, &Column{Name: name, Comment: p.elementComment(start), Type: c.resolve(typ)})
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
	t := &Type{QName: name, Kind: Domain, Comment: commentsOn(p.tokens)}
	p.accept("as")
	base, err := p.typ()
	if err != nil {
		c.Unmodelled = append(c.Unmodelled, p.statement("domain", name))
		return nil
	}
	t.Base = c.resolve(base)
	if t.Base.Type != nil && !t.Base.Array {
		t.Default = t.Base.Type.Default
	}
	c.Types = append(c.Types, t)
	for !p.done() {
		start := p.pos
		clause := p.entry("")
		if err := p.domainOption(c, t); err != nil {
			p.pos = start + 1
			p.until(domainOptions...)
			clause.Type = t
			clause.Object = excerpt(p.tokens[start:p.pos])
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
		c.addDomainCheck(t, conName, tokens)
	default:
		return errNotModelled
	}
	return nil
}
