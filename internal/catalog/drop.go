package catalog

import (
	"errors"
	"fmt"
)

func (p *parser) dropNames() (names []QName, cascade bool, err error) {
	for {
		name, err := p.qname()
		if err != nil {
			return nil, false, err
		}
		names = append(names, name)
		if !p.accept(",") {
			break
		}
	}
	cascade = p.cascade()
	if !p.done() {
		return nil, false, errNotModelled
	}
	return names, cascade, nil
}

func dropTable(c *Catalog, p *parser) error {
	ifExists := p.accept("if exists")
	names, cascade, err := p.dropNames()
	if err != nil {
		return err
	}
	for i, name := range names {
		names[i] = c.listedName(name)
		temporaryMayStillExist := names[i] != name
		if temporaryMayStillExist && c.findTable(name) != nil {
			return errNotModelled
		}
		if c.findTable(name) == nil && !c.isListed(names[i]) && !ifExists {
			return fmt.Errorf("table %s does not exist", name)
		}
	}
	return c.drop(names, cascade)
}

func dropType(c *Catalog, p *parser) error {
	ifExists := p.accept("if exists")
	names, cascade, err := p.dropNames()
	if err != nil {
		return err
	}
	mayBeFromExtension := false
	for _, name := range names {
		mayBeFromExtension = mayBeFromExtension || c.findType(name) == nil && !c.isListed(name)
	}
	if err := c.drop(names, cascade); err != nil {
		return err
	}
	if mayBeFromExtension {
		return ignoreIf(ifExists, errNotModelled)
	}
	return nil
}

func dropSchema(c *Catalog, p *parser) error {
	p.accept("if exists")
	names, cascade, err := p.dropNames()
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range names {
		errs = append(errs, c.dropSchema(name.Name, cascade))
	}
	return errors.Join(errs...)
}

func dropIndex(c *Catalog, p *parser) error {
	p.accept("concurrently")
	ifExists := p.accept("if exists")
	names, cascade, err := p.dropNames()
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range names {
		errs = append(errs, c.dropIndex(name, ifExists, cascade))
	}
	return errors.Join(errs...)
}

func dropListed(c *Catalog, p *parser) error {
	for _, kind := range listedKinds {
		if !p.accept(kind.words) {
			continue
		}
		ifExists := p.accept("if exists")
		switch {
		case kind.ownerWord != "":
			return dropOwned(c, p, kind.words, ifExists)
		case outsideRelationNames[kind.words]:
			return dropFunctions(c, p, kind.words, ifExists)
		}
		names, cascade, err := p.dropNames()
		if err != nil {
			return err
		}
		known := true
		for i, name := range names {
			names[i] = c.listedName(name)
			known = known && c.isListed(names[i])
		}
		if err := c.drop(names, cascade); err != nil {
			return err
		}
		if !known {
			return ignoreIf(ifExists, errNotModelled)
		}
		return nil
	}
	return errNotModelled
}

func dropOwned(c *Catalog, p *parser, kind string, ifExists bool) error {
	name, err := p.name()
	if err != nil {
		return err
	}
	owner, err := p.owner("on")
	if err != nil {
		return err
	}
	if !c.removeListed(c.owned(p.statement(kind, QName{Name: name}), owner)) {
		return ignoreIf(ifExists, errNotModelled)
	}
	return nil
}

func dropFunctions(c *Catalog, p *parser, kind string, ifExists bool) error {
	var names []string
	known := true
	for {
		name, err := p.qname()
		if err != nil {
			return err
		}
		if p.at("(") {
			if _, err := p.group(); err != nil {
				return err
			}
		}
		names = append(names, name.Name)
		known = c.removeListed(p.statement(kind, name)) && known
		if !p.accept(",") {
			break
		}
	}
	if !known && !ifExists {
		return errNotModelled
	}
	if !p.cascade() {
		return nil
	}
	var errs []error
	for _, name := range names {
		errs = append(errs, c.errIfMentioned(name), c.errIfCascadeMayDropListed(nil, name))
	}
	return errors.Join(errs...)
}
