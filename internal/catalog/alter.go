package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

// action is one change of an ALTER statement.
type action struct {
	pass  pass
	apply func() error
	entry Unmodelled // lists the action if apply returns errNotModelled
}

// pass orders the actions of one statement. Postgres does not run them in the order written:
// ADD COLUMN a, DROP COLUMN a replaces the column.
type pass int

const (
	passDrop pass = iota
	passType
	passAddColumn
	passAddKey
	passRest
)

func notModelled() error {
	return errNotModelled
}

func one(pass pass, apply func() error) ([]action, error) {
	return []action{{pass: pass, apply: apply}}, nil
}

func ignoreIf(ifExists bool, err error) error {
	if ifExists {
		return nil
	}
	return err
}

// actions reads the list of actions of a statement. One that read does not understand is only listed.
func (p *parser) actions(read func() ([]action, error)) ([]action, error) {
	var actions []action
	for {
		if p.done() {
			return nil, errNotModelled
		}
		start := p.pos
		entry := p.entry("")
		parsed, err := read()
		if err != nil || !p.atActionEnd() {
			p.pos = start
			p.unread()
			parsed = []action{{pass: passRest, apply: notModelled}}
		}
		entry.Object = excerpt(p.tokens[start:p.pos])
		for _, a := range parsed {
			a.entry = entry
			actions = append(actions, a)
		}
		if p.done() {
			return actions, nil
		}
		if err := p.expect(","); err != nil {
			return nil, err
		}
	}
}

func (p *parser) atActionEnd() bool {
	return p.done() || p.at(",")
}

func runActions(actions []action, list func(Unmodelled)) error {
	slices.SortStableFunc(actions, func(a, b action) int { return cmp.Compare(a.pass, b.pass) })
	for _, a := range actions {
		err := a.apply()
		if errors.Is(err, errNotModelled) {
			list(a.entry)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// alterListed follows the name of a relation that the catalog leaves out.
func alterListed(c *Catalog, p *parser, name QName) error {
	name = c.listedName(name)
	to := name
	var err error
	switch {
	case p.accept("rename to"):
		to.Name, err = p.name()
	case p.accept("set schema"):
		to.Schema, err = p.name()
	default:
		err = errNotModelled
	}
	if err != nil || !p.done() || !c.isListed(name) {
		return errNotModelled
	}
	for i := range c.Unmodelled {
		if u := &c.Unmodelled[i]; u.isRelation(name) {
			u.Name = to
		} else if u.On == name {
			u.On = to
		}
	}
	return c.checkMentions(name.Name)
}

func (p *parser) cascade() bool {
	return p.acceptAny("cascade", "restrict") == "cascade"
}

// rename reads the old and the new name.
func (p *parser) rename() (from, to string, err error) {
	if from, err = p.name(); err != nil {
		return "", "", err
	}
	if err = p.expect("to"); err != nil {
		return "", "", err
	}
	to, err = p.name()
	return from, to, err
}

// actionComment returns the comments on what the action from the token start adds. A comment above
// the statement counts too if there is no other action.
func (p *parser) actionComment(start int) string {
	if p.done() && !p.tokens[start-1].Is(",") {
		start = 0
	}
	return p.comment(start)
}

func alterRelation(c *Catalog, p *parser) error {
	p.accept("if exists")
	name, err := p.qname()
	if err != nil {
		return err
	}
	return alterListed(c, p, name)
}

func alterIndex(c *Catalog, p *parser) error {
	ifExists := p.accept("if exists")
	name, err := p.qname()
	if err != nil {
		return err
	}
	if c.findIndex(name) != nil {
		return renameIndex(c, p, name)
	}
	if c.isListed(name) {
		return alterListed(c, p, name)
	}
	if c.hasUnknownIndex(name.Schema) {
		return errNotModelled
	}
	return ignoreIf(ifExists, fmt.Errorf("index %s does not exist", name))
}

func renameIndex(c *Catalog, p *parser, name QName) error {
	if err := p.expect("rename to"); err != nil {
		return err
	}
	to, err := p.name()
	if err != nil || !p.done() {
		return errNotModelled
	}
	if err := c.claim(QName{name.Schema, to}); err != nil {
		return err
	}
	*c.findIndex(name) = to
	return nil
}

func alterSchema(c *Catalog, p *parser) error {
	from, err := p.name()
	if err != nil {
		return err
	}
	if err := p.expect("rename to"); err != nil {
		return err
	}
	to, err := p.name()
	if err != nil || !p.done() {
		return errNotModelled
	}
	return c.renameSchema(from, to)
}
