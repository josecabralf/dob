package catalog

import "strings"

type Index struct {
	Name       string
	Unique     bool
	Method     string
	Columns    []*Column // nil in place of an expression
	Definition *Expr     // the column list and what follows it, up to WHERE
	Where      *Expr
}

func (c *Catalog) addIndex(t *Table, def indexDef) error {
	definition := &Expr{tokens: def.definition, refs: map[int]*Column{}}
	index := &Index{Unique: def.unique, Method: def.method, Definition: definition}
	var names []string
	for _, key := range def.keys {
		var col *Column
		if key.column != "" {
			columns, err := t.columns([]string{key.column})
			if err != nil {
				return err
			}
			col = columns[0]
			names = append(names, key.column)
		} else {
			names = append(names, expressionName(def.definition[key.from:key.to]))
		}
		definition.bind(t, key.from, key.to)
		if !key.included {
			index.Columns = append(index.Columns, col)
		}
	}
	if def.where != nil {
		index.Where = newExpr(def.where, t)
	}
	index.Name = def.name
	if index.Name == "" {
		index.Name = freeName(t.Name, strings.Join(distinctNames(names), "_"), "idx", func(name string) bool {
			return c.hasRelation(QName{t.Schema, name})
		})
	}
	t.Indexes = append(t.Indexes, index)
	return nil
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
