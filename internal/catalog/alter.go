package catalog

import "fmt"

// action is one change of an ALTER TABLE.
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

// alterListed follows the name of a relation that the catalog leaves out.
func alterListed(c *Catalog, p *parser, name QName) error {
	if temporary := (QName{"pg_temp", name.Name}); name.Schema == "public" && c.isListed(temporary) {
		name = temporary
	}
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
		}
	}
	return nil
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

func missingUnless(ifExists bool, format string, args ...any) error {
	if ifExists {
		return nil
	}
	return fmt.Errorf(format, args...)
}
