package catalog

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

// DescribeTypes keeps the descriptions from the config. It returns a warning for each type that
// does not need one.
func (c *Catalog) DescribeTypes(types map[string]string) (warnings []string, err error) {
	c.Described = map[string]string{}
	for _, key := range slices.Sorted(maps.Keys(types)) {
		path := dottedName(key)
		if len(path) != 1 && len(path) != 2 {
			return nil, fmt.Errorf("types: %s is not the name of a type", key)
		}
		name := qualified(path)
		text := strings.Join(strings.Fields(types[key]), " ")
		switch {
		case text == "":
			return nil, fmt.Errorf("types: %s has no description", key)
		case c.Described[name.String()] != "":
			return nil, fmt.Errorf("types: %s is listed twice", key)
		case c.findType(name) != nil, c.findTable(name) != nil: // a table is also a type
			warnings = append(warnings, fmt.Sprintf("types: ignored %s, because a migration defines it", key))
		default:
			c.Described[name.String()] = text
		}
	}
	return warnings, nil
}

// AddRelations adds the references from the config, and returns a warning for each one that it skips.
func (c *Catalog) AddRelations(relations map[string]string) (warnings []string, err error) {
	for _, from := range slices.Sorted(maps.Keys(relations)) {
		to := relations[from]
		t, col, problem, err := c.relationEnd(from)
		if err != nil {
			return nil, err
		}
		target, targetCol, targetProblem, err := c.relationEnd(to)
		if err != nil {
			return nil, err
		}
		if problem = cmp.Or(problem, targetProblem); problem != "" {
			warnings = append(warnings, fmt.Sprintf("relations: skipped %s -> %s: %s", from, to, problem))
			continue
		}
		columns, targets := []*Column{col}, []*Column{targetCol}
		if slices.ContainsFunc(t.Relations, func(con *Constraint) bool { return slices.Equal(con.Columns, columns) }) {
			return nil, fmt.Errorf("relations: %s is listed twice", from)
		}
		if slices.ContainsFunc(t.Constraints, func(con *Constraint) bool {
			return con.Ref != nil && slices.Equal(con.Columns, columns) && slices.Equal(con.Ref.Columns, targets)
		}) {
			warnings = append(warnings, fmt.Sprintf("relations: skipped %s -> %s: a foreign key enforces it", from, to))
			continue
		}
		ref := &ForeignRef{Table: target, Columns: targets}
		t.Relations = append(t.Relations, &Constraint{Kind: Foreign, Columns: columns, Ref: ref})
	}
	return warnings, nil
}

// relationEnd finds a column that the config names, or says why the diagram has no place for it.
func (c *Catalog) relationEnd(text string) (t *Table, col *Column, problem string, err error) {
	path := dottedName(text)
	last := len(path) - 1
	if last != 1 && last != 2 {
		return nil, nil, "", fmt.Errorf("relations: %q is not a column, write schema.table.column or table.column", text)
	}
	name := qualified(path[:last])
	t = c.findTable(name)
	if t != nil {
		col = t.findColumn(path[last])
	}
	switch {
	case col == nil && (c.isListed(name) || t != nil && t.root().Partial):
		problem = text + ` is not in the diagram, see "Not modelled"`
	case col == nil:
		problem = text + " does not exist"
	case t.Parent != nil:
		problem = fmt.Sprintf("%s is a partition of %s, use %s.%s", t, t.root(), t.root(), lexer.QuoteName(col.Name))
	}
	return t, col, problem, nil
}

// dottedName splits a name from the config, which has the syntax of SQL. A reserved word needs no
// quotes. The result is nil if the text is not a name.
func dottedName(text string) []string {
	tokens, err := lexer.Lex(text)
	if err != nil || len(tokens)%2 == 0 {
		return nil
	}
	var path []string
	for i, t := range tokens {
		switch {
		case i%2 == 1 && t.Is("."):
		case i%2 == 0 && (t.Kind == lexer.Word || t.Kind == lexer.Quoted):
			path = append(path, t.Text)
		default:
			return nil
		}
	}
	return path
}
