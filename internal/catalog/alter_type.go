package catalog

import (
	"errors"
	"fmt"
	"slices"
)

func alterType(c *Catalog, p *parser) error {
	name, err := p.qname()
	if err != nil {
		return err
	}
	t := c.findType(name)
	if t == nil {
		// An extension or a DO block can have created it.
		return alterListed(c, p, name)
	}
	read := func() ([]action, error) { return p.typeAction(c, t) }
	if t.Kind == Domain {
		read = func() ([]action, error) { return p.domainAction(c, t) }
	}
	actions, err := p.actions(read)
	if err != nil {
		return err
	}
	return runActions(actions, func(entry Unmodelled) {
		entry.Type = t
		c.Unmodelled = append(c.Unmodelled, entry)
	})
}

func (p *parser) renameTypeAction(c *Catalog, t *Type) ([]action, error) {
	verb := p.acceptAny("rename to", "set schema")
	name, err := p.name()
	if verb == "" || err != nil {
		return nil, errNotModelled
	}
	return one(passRest, func() error {
		if verb == "set schema" {
			return c.renameType(t, QName{name, t.Name})
		}
		return c.renameType(t, QName{t.Schema, name})
	})
}

func (p *parser) typeAction(c *Catalog, t *Type) ([]action, error) {
	switch {
	case p.accept("add value"):
		ifNotExists := p.accept("if not exists")
		value, err := p.text()
		if err != nil {
			return nil, err
		}
		where, neighbor := p.acceptAny("before", "after"), ""
		if where != "" {
			if neighbor, err = p.text(); err != nil {
				return nil, err
			}
		}
		return one(passRest, func() error {
			if ifNotExists && slices.Contains(t.Values, value) {
				return nil
			}
			return t.addValue(value, where, neighbor)
		})
	case p.accept("rename value"):
		from, err := p.text()
		if err != nil {
			return nil, err
		}
		if err := p.expect("to"); err != nil {
			return nil, err
		}
		to, err := p.text()
		if err != nil {
			return nil, err
		}
		return one(passRest, func() error { return c.renameValue(t, from, to) })
	case p.accept("rename attribute"):
		from, to, err := p.rename()
		p.cascade()
		return []action{{apply: func() error { return c.renameField(t, from, to) }}}, err
	case p.accept("add attribute"):
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		return p.fieldType(passAddColumn, func(typ TypeRef) error {
			if t.findField(name) != nil {
				return fmt.Errorf("attribute %q already exists in %s", name, t)
			}
			t.Fields = append(t.Fields, &Column{Name: name, Type: c.resolve(typ)})
			return nil
		})
	case p.accept("alter attribute"):
		name, err := p.name()
		if err != nil || p.acceptAny("type", "set data type") == "" {
			return nil, errNotModelled
		}
		return p.fieldType(passType, func(typ TypeRef) error {
			field, err := t.field(name)
			if err != nil {
				return err
			}
			field.Type = c.resolve(typ)
			return nil
		})
	case p.accept("drop attribute"):
		ifExists := p.accept("if exists")
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		p.cascade()
		return one(passDrop, func() error {
			field, err := t.field(name)
			if err != nil {
				return ignoreIf(ifExists, err)
			}
			t.Fields = slices.DeleteFunc(t.Fields, func(other *Column) bool { return other == field })
			return nil
		})
	}
	return p.renameTypeAction(c, t)
}

// fieldType reads the type of an attribute, and lists the action if it has a collation too.
func (p *parser) fieldType(pass pass, apply func(TypeRef) error) ([]action, error) {
	typ, err := p.typ()
	if err != nil {
		return nil, err
	}
	collated := p.accept("collate")
	if collated {
		if _, err := p.path(); err != nil {
			return nil, err
		}
	}
	p.cascade()
	return one(pass, func() error {
		if err := apply(typ); err != nil || !collated {
			return err
		}
		return errNotModelled
	})
}

func (p *parser) domainAction(c *Catalog, t *Type) ([]action, error) {
	change := func(change func()) ([]action, error) {
		return one(passRest, func() error {
			change()
			return nil
		})
	}
	switch {
	case p.accept("set default"):
		value := p.until()
		if len(value) == 0 {
			return nil, errNotModelled
		}
		return change(func() { t.Default = &Expr{tokens: value} })
	case p.accept("drop default"):
		return change(func() { t.Default = nil })
	case p.accept("set not null"):
		return change(func() { t.NotNull = true })
	case p.accept("drop not null"):
		return change(func() { t.NotNull = false })
	case p.accept("add"):
		def, err := p.constraint("")
		if err != nil || def.kind != Check {
			return nil, errNotModelled
		}
		return change(func() {
			con := c.addDomainCheck(t, def.name, def.check)
			for _, entry := range def.listed {
				entry.Type = t
				entry.Constraint = con
				c.Unmodelled = append(c.Unmodelled, entry)
			}
		})
	case p.accept("drop constraint"):
		ifExists := p.accept("if exists")
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		p.cascade()
		return one(passRest, func() error {
			con, err := c.domainCheck(t, name)
			if err != nil {
				return ignoreIf(ifExists && !errors.Is(err, errNotModelled), err)
			}
			t.Checks = slices.DeleteFunc(t.Checks, func(other *Constraint) bool { return other == con })
			c.unlist(func(u Unmodelled) bool { return u.Constraint == con })
			return nil
		})
	case p.accept("validate constraint"):
		name, err := p.name()
		return []action{{apply: func() error {
			con, err := c.domainCheck(t, name)
			if err != nil {
				return err
			}
			c.validate(con)
			return nil
		}}}, err
	case p.accept("rename constraint"):
		from, to, err := p.rename()
		return []action{{apply: func() error {
			con, err := c.domainCheck(t, from)
			if err != nil {
				return err
			}
			con.Name = to
			return nil
		}}}, err
	}
	return p.renameTypeAction(c, t)
}
