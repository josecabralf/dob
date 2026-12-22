package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type Table struct {
	QName
	Partial     bool // it has columns that dob could not read
	Columns     []*Column
	Constraints []*Constraint
	Indexes     []*Index
	Partition   *Partition // nil unless partitioned

	// A partition has the columns, constraints, and indexes of its parent.
	// Its own lists are empty.
	Parent *Table
	Bound  *Expr
}

type Column struct {
	Name      string
	Type      TypeRef
	NotNull   bool
	Default   *Expr
	Identity  Identity
	Generated *Expr
}

type Identity string

const (
	IdentityAlways    Identity = "identity always"
	IdentityByDefault Identity = "identity by default"
	Serial            Identity = "serial"
)

// root returns the table that holds the columns of t.
func (t *Table) root() *Table {
	for t.Parent != nil {
		t = t.Parent
	}
	return t
}

func (t *Table) findColumn(name string) *Column {
	for _, col := range t.root().Columns {
		if col.Name == name {
			return col
		}
	}
	return nil
}

// columns returns the columns that a statement names.
func (t *Table) columns(names []string) ([]*Column, error) {
	var columns []*Column
	for _, name := range names {
		col := t.findColumn(name)
		if col == nil && t.root().Partial {
			return nil, errNotModelled
		}
		if col == nil {
			return nil, fmt.Errorf("column %q does not exist in %s", name, t)
		}
		columns = append(columns, col)
	}
	return columns, nil
}

func columnNames(columns []*Column) []string {
	var names []string
	for _, col := range columns {
		names = append(names, col.Name)
	}
	return names
}

// addTable adds the parts of a table in an order in which each part finds the ones it needs.
// Postgres creates checks before keys, which decides who gets a generated name first.
func (c *Catalog) addTable(def tableDef) error {
	if c.hasRelation(def.name) {
		return existsError(def.name)
	}
	t := &Table{QName: def.name, Partial: def.partial}
	c.Tables = append(c.Tables, t)
	c.list(t, def.listed...)
	for _, d := range def.columns {
		t.Columns = append(t.Columns, c.newColumn(d))
		c.list(t, d.listed...)
	}
	for i, d := range def.columns {
		if d.generated != nil {
			t.Columns[i].Generated = newExpr(d.generated, t)
		}
	}
	if def.strategy != "" {
		t.Partition = &Partition{Strategy: def.strategy, Key: newExpr(def.partitionKey, t)}
	}

	var checks, keys, foreign []constraintDef
	for _, d := range def.constraints {
		switch d.kind {
		case Check:
			checks = append(checks, d)
		case Foreign:
			foreign = append(foreign, d)
		default:
			keys = append(keys, d)
		}
	}
	for _, d := range slices.Concat(checks, mergeKeys(keys), foreign) {
		if err := c.addConstraint(t, d); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) newColumn(def columnDef) *Column {
	col := &Column{
		Name:     def.name,
		Type:     c.resolve(def.typ),
		NotNull:  def.notNull,
		Identity: def.identity,
	}
	if def.defaultValue != nil {
		col.Default = &Expr{tokens: def.defaultValue}
	}
	return col
}

// Facts describes the column without its name and type.
func (col *Column) Facts() []string {
	var facts []string
	if !col.NotNull {
		facts = append(facts, "null")
	}
	if col.Default != nil {
		facts = append(facts, "default "+col.Default.String())
	}
	if col.Identity != "" {
		facts = append(facts, string(col.Identity))
	}
	if col.Generated != nil {
		facts = append(facts, "generated as "+col.Generated.String())
	}
	return facts
}

// QuoteNames writes a list of columns as SQL needs it.
func QuoteNames(columns []*Column) string {
	var names []string
	for _, col := range columns {
		names = append(names, lexer.QuoteName(col.Name))
	}
	return strings.Join(names, ", ")
}
