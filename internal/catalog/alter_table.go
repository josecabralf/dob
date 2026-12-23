package catalog

import (
	"errors"
	"fmt"
)

func alterTable(c *Catalog, p *parser) error {
	ifExists := p.accept("if exists")
	p.accept("only")
	name, err := p.qname()
	if err != nil {
		return err
	}
	p.accept("*")
	t, err := c.table(name)
	if errors.Is(err, errNotModelled) {
		return alterListed(c, p, name)
	}
	if err != nil && c.findIndex(name) != nil {
		return renameIndex(c, p, name)
	}
	if err != nil {
		return ignoreIf(ifExists, err)
	}
	actions, err := p.actions(func() ([]action, error) { return p.tableActions(c, t) })
	if err != nil {
		return err
	}
	return runActions(actions, func(entry Unmodelled) { c.list(t, entry) })
}

func (p *parser) tableActions(c *Catalog, t *Table) ([]action, error) {
	if p.accept("owner to") {
		p.skip()
		return nil, nil
	}
	start := p.pos
	// INHERIT and OF tie the table to another one, which can then add columns to it.
	addsColumns := t.Parent == nil && p.atAny("add", "inherit", "of")
	actions, err := p.knownTableActions(c, t)
	if addsColumns && (err != nil || !p.atActionEnd()) {
		p.pos = start
		p.unread()
		return []action{{pass: passRest, apply: func() error {
			t.Incomplete = true
			return errNotModelled
		}}}, nil
	}
	return actions, err
}

func (p *parser) knownTableActions(c *Catalog, t *Table) ([]action, error) {
	divergesFromParent := t.Parent != nil && !p.atAny("rename to", "set schema", "attach partition", "detach partition")
	if divergesFromParent {
		p.unread()
		return one(passRest, notModelled)
	}
	start := p.pos
	switch {
	case p.accept("add"):
		if p.atAny(constraintStarts...) {
			return p.addConstraint(c, t, start)
		}
		p.accept("column")
		return p.addColumn(c, t, start)
	case p.accept("drop constraint"):
		ifExists := p.accept("if exists")
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		cascade := p.cascade()
		return one(passDrop, func() error { return c.dropConstraint(t, name, ifExists, cascade) })
	case p.accept("drop"):
		p.accept("column")
		ifExists := p.accept("if exists")
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		cascade := p.cascade()
		return one(passDrop, func() error {
			if ifExists && !t.Incomplete && t.findColumn(name) == nil {
				return nil
			}
			columns, err := t.columns([]string{name})
			if err != nil {
				return err
			}
			err = c.dropColumn(t, columns[0], cascade)
			if err == nil && cascade {
				return c.errIfCascadeMayDropListed(t, t.Name, name)
			}
			return err
		})
	case p.accept("alter"):
		p.accept("column")
		return p.alterColumn(c, t)
	case p.accept("rename to"):
		name, err := p.name()
		return []action{{apply: func() error { return c.renameTable(t, QName{t.Schema, name}) }}}, err
	case p.accept("set schema"):
		name, err := p.name()
		return []action{{apply: func() error { return c.renameTable(t, QName{name, t.Name}) }}}, err
	case p.accept("validate constraint"):
		name, err := p.name()
		return []action{{pass: passRest, apply: func() error {
			con, err := c.constraint(t, name)
			if err != nil {
				return err
			}
			c.validate(con)
			return nil
		}}}, err
	case p.accept("rename constraint"):
		from, to, err := p.rename()
		return []action{{apply: func() error { return c.renameConstraint(t, from, to) }}}, err
	case p.accept("rename"):
		p.accept("column")
		from, to, err := p.rename()
		return []action{{apply: func() error { return t.renameColumn(from, to) }}}, err
	case p.accept("attach partition"):
		return p.attachPartition(c, t)
	case p.accept("detach partition"):
		entry := p.entry("")
		name, err := p.qname()
		p.accept("concurrently")
		return []action{{apply: func() error { return c.detachPartition(t, name, entry) }}}, err
	}
	return nil, errNotModelled
}

func (p *parser) addConstraint(c *Catalog, t *Table, start int) ([]action, error) {
	from := p.pos
	def, err := p.constraint("")
	if err != nil || !p.atActionEnd() {
		p.pos = from
		entry := p.unreadConstraint()
		return []action{{pass: passRest, apply: func() error {
			c.list(t, entry)
			return nil
		}}}, nil
	}
	def.comment = p.actionComment(start)
	return []action{c.constraintAction(t, def)}, nil
}

func (c *Catalog) constraintAction(t *Table, def constraintDef) action {
	a := action{pass: passRest, apply: func() error { return c.addConstraint(t, def) }}
	isKey := def.kind == Primary || def.kind == Unique
	switch {
	case def.usingIndex != "":
		a.pass = passUseIndex
	case isKey && def.ofColumn:
		a.pass = passAddColumnKey
	case isKey:
		a.pass = passAddKey
	case def.ofColumn:
		a.pass = passAddColumnConstraint
	}
	return a
}

func (p *parser) addColumn(c *Catalog, t *Table, start int) ([]action, error) {
	ifNotExists := p.accept("if not exists")
	def, err := p.column()
	if err != nil {
		return nil, err
	}
	def.comment = p.actionComment(start)
	added := false
	actions := []action{{pass: passAddColumn, apply: func() error {
		if ifNotExists && t.findColumn(def.name) != nil {
			return nil
		}
		if ifNotExists && t.Incomplete {
			return errNotModelled
		}
		if err := c.addColumnWithoutGenerated(t, def); err != nil {
			return err
		}
		added = true
		t.findColumn(def.name).Generated = newExpr(def.generated, t)
		return nil
	}}}
	for _, d := range inOrder(def.constraints) {
		con := c.constraintAction(t, d)
		add := con.apply
		con.apply = func() error {
			if !added {
				return nil
			}
			return add()
		}
		actions = append(actions, con)
	}
	return actions, nil
}

func (p *parser) alterColumn(c *Catalog, t *Table) ([]action, error) {
	name, err := p.name()
	if err != nil {
		return nil, err
	}
	change := func(pass pass, apply func(*Column) error) ([]action, error) {
		return []action{{pass: pass, apply: func() error {
			columns, err := t.columns([]string{name})
			if err != nil {
				return err
			}
			return apply(columns[0])
		}}}, nil
	}
	unreadOptions := func() []Unmodelled {
		entry := p.entry("")
		tokens := p.until()
		if len(tokens) == 0 {
			return nil
		}
		entry.Object = excerpt(tokens)
		return []Unmodelled{entry}
	}
	switch {
	case p.accept("type"), p.accept("set data type"):
		typ, err := p.typ()
		if err != nil {
			return nil, err
		}
		collation := p.entry("")
		start := p.pos
		if p.accept("collate") {
			if _, err := p.path(); err != nil {
				return nil, err
			}
			collation.Object = excerpt(p.tokens[start:p.pos])
		}
		if p.accept("using") {
			p.until()
		}
		return change(passType, func(col *Column) error {
			col.Default = col.Default.changeType(col.Type)
			col.Type = c.resolve(typ)
			if collation.Object != "" {
				c.listColumn(t, col, collation)
			}
			return nil
		})
	case p.accept("set default"):
		value := p.until()
		if len(value) == 0 {
			return nil, errNotModelled
		}
		return change(passRest, func(col *Column) error {
			col.setDefault(&Expr{tokens: value})
			return nil
		})
	case p.accept("drop default"):
		return change(passDrop, func(col *Column) error {
			col.setDefault(nil)
			return nil
		})
	case p.accept("set not null"):
		return change(passRest, func(col *Column) error {
			col.NotNull = true
			return nil
		})
	case p.accept("drop not null"):
		return change(passDrop, func(col *Column) error {
			col.NotNull = false
			return nil
		})
	case p.atAny("add generated", "set generated"):
		p.pos++
		identity, err := p.identity()
		if err != nil {
			return nil, err
		}
		p.accept("as identity")
		options := unreadOptions()
		return change(passRest, func(col *Column) error {
			col.Identity = identity
			c.listColumn(t, col, options...)
			return nil
		})
	case p.accept("drop identity"):
		ifExists := p.accept("if exists")
		return change(passDrop, func(col *Column) error {
			if col.Identity != IdentityAlways && col.Identity != IdentityByDefault {
				return ignoreIf(ifExists, fmt.Errorf("column %q of %s has no identity", name, t))
			}
			col.Identity = ""
			return nil
		})
	case p.accept("set expression as"):
		expression, err := p.group()
		if err != nil {
			return nil, err
		}
		return change(passRest, func(col *Column) error {
			col.Generated = newExpr(expression, t)
			return nil
		})
	case p.accept("drop expression"):
		ifExists := p.accept("if exists")
		return change(passDrop, func(col *Column) error {
			if col.Generated == nil {
				return ignoreIf(ifExists, fmt.Errorf("column %q of %s is not generated", name, t))
			}
			col.Generated = nil
			return nil
		})
	}
	return nil, errNotModelled
}

func (p *parser) identity() (Identity, error) {
	switch p.acceptAny("generated always", "generated by default") {
	case "generated always":
		return IdentityAlways, nil
	case "generated by default":
		return IdentityByDefault, nil
	}
	return "", errNotModelled
}

func (p *parser) attachPartition(c *Catalog, parent *Table) ([]action, error) {
	entry := p.entry("")
	name, err := p.qname()
	if err != nil {
		return nil, err
	}
	bound, err := p.bound()
	return []action{{apply: func() error {
		t, err := c.table(name)
		if err != nil {
			return err
		}
		c.attachPartition(parent, t, &Expr{tokens: bound}, entry)
		return nil
	}}}, err
}
