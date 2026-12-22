package catalog

// alterTable lists the change. The table can then have columns that the catalog does not know.
func alterTable(c *Catalog, p *parser) error {
	p.accept("if exists")
	p.accept("only")
	name, err := p.qname()
	if err != nil {
		return err
	}
	t, err := c.table(name)
	if err != nil {
		return errNotModelled
	}
	t.root().Partial = true
	c.list(t, Unmodelled{Object: excerpt(p.tokens[p.pos:]), File: p.file, Line: p.tokens[0].Line})
	return nil
}
