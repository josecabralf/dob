package catalog

import (
	"fmt"
	"slices"
)

type Index struct {
	Name       string
	Comment    string
	Unique     bool
	Method     string
	Columns    []*Column // nil in place of an expression
	Definition *Expr     // the column list and what follows it, up to WHERE
	Where      *Expr
}

func (c *Catalog) addIndex(t *Table, def indexDef) error {
	definition := &Expr{tokens: def.definition, refs: map[int]*Column{}}
	index := &Index{Name: def.name, Comment: def.comment, Unique: def.unique, Method: def.method, Definition: definition}
	for _, key := range def.keys {
		var col *Column
		if key.column != "" {
			columns, err := t.columns([]string{key.column})
			if err != nil {
				return err
			}
			col = columns[0]
		}
		definition.bind(t, key.from, key.to)
		if !key.included {
			index.Columns = append(index.Columns, col)
		}
	}
	index.Where = newExpr(def.where, t)
	t.Indexes = append(t.Indexes, index)
	return nil
}

func (c *Catalog) removeIndex(t *Table, index *Index, cascade bool) error {
	t.Indexes = slices.DeleteFunc(t.Indexes, func(other *Index) bool { return other == index })
	if !index.Unique || index.Where != nil {
		return nil
	}
	return c.releaseKey(t, index.Columns, cascade)
}

// findIndex returns where the name of an index is. The index of a key has the name of its constraint.
func (c *Catalog) findIndex(name QName) *string {
	for _, t := range c.Tables {
		if t.Schema != name.Schema {
			continue
		}
		for _, index := range t.Indexes {
			if index.Name == name.Name {
				return &index.Name
			}
		}
		for _, con := range t.Constraints {
			if con.Name == name.Name && (con.Kind == Primary || con.Kind == Unique) {
				return &con.Name
			}
		}
	}
	return nil
}

func (c *Catalog) dropIndex(name QName, ifExists, cascade bool) error {
	for _, t := range c.Tables {
		for _, index := range t.Indexes {
			if t.Schema == name.Schema && index.Name == name.Name {
				return c.removeIndex(t, index, cascade)
			}
		}
	}
	switch {
	case c.unlist(func(u Unmodelled) bool { return u.isRelation(name) }):
		return nil
	case c.hasUnknownIndex(name.Schema):
		return errNotModelled
	}
	return ignoreIf(ifExists, fmt.Errorf("index %s does not exist", name))
}

// hasUnknownIndex tells whether a schema can have an index that the catalog does not know.
func (c *Catalog) hasUnknownIndex(schema string) bool {
	return slices.ContainsFunc(c.Tables, func(t *Table) bool {
		return t.Schema == schema && (t.Partial || t.Parent != nil)
	}) || slices.ContainsFunc(c.Unmodelled, func(u Unmodelled) bool {
		return u.Table != nil && u.Table.Schema == schema && u.Kind == "constraint"
	})
}

// IsPlainUnique tells whether the UK mark on a column says all there is to say about the index.
func (index *Index) IsPlainUnique() bool {
	const oneColumn = 3 // with its parentheses
	return index.Unique && index.Where == nil && index.Columns[0] != nil && len(index.Definition.tokens) == oneColumn
}

func (index *Index) String() string {
	text := "index "
	if index.Unique {
		text = "unique index "
	}
	if index.Method != "btree" {
		text += index.Method + " "
	}
	text += index.Definition.String()
	if index.Where != nil {
		text += " where " + index.Where.String()
	}
	return text
}
