package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/josecabralf/dob/internal/lexer"
)

type Table struct {
	QName
	Comment     string
	Partial     bool // it has columns that dob could not read
	Columns     []*Column
	Constraints []*Constraint
	Indexes     []*Index
	Relations   []*Constraint // foreign keys that only the config knows
	Partition   *Partition    // nil unless partitioned

	// A partition has the columns, constraints, and indexes of its parent.
	// Its own lists are empty.
	Parent *Table
	Bound  *Expr
}

type Column struct {
	Name      string
	Comment   string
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

func columnExistsError(t *Table, name string) error {
	return fmt.Errorf("column %q already exists in %s", name, t)
}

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
	if err := c.claim(def.name); err != nil {
		return err
	}
	t := &Table{QName: def.name, Comment: def.comment, Partial: def.partial}
	c.Tables = append(c.Tables, t)
	c.list(t, def.listed...)
	for _, d := range def.columns {
		if err := c.addColumn(t, d); err != nil {
			return err
		}
	}
	for i, d := range def.columns {
		t.Columns[i].Generated = newExpr(d.generated, t)
	}
	if def.strategy != "" {
		t.Partition = &Partition{Strategy: def.strategy, Key: newExpr(def.partitionKey, t)}
	}

	for _, d := range inOrder(def.constraints) {
		if err := c.addConstraint(t, d); err != nil {
			return err
		}
	}
	return nil
}

// addColumn leaves out the generated expression, which can use a later column.
func (c *Catalog) addColumn(t *Table, def columnDef) error {
	if t.findColumn(def.name) != nil {
		return columnExistsError(t, def.name)
	}
	col := &Column{
		Name:     def.name,
		Comment:  def.comment,
		Type:     c.resolve(def.typ),
		NotNull:  def.notNull,
		Identity: def.identity,
	}
	if def.defaultValue != nil {
		col.Default = &Expr{tokens: def.defaultValue}
	}
	t.Columns = append(t.Columns, col)
	c.listColumn(t, col, def.listed...)
	return nil
}

func (c *Catalog) listColumn(t *Table, col *Column, entries ...Unmodelled) {
	for _, u := range entries {
		u.Column = col
		c.list(t, u)
	}
}

// dropColumn drops the indexes and constraints that use the column too. With CASCADE, Postgres
// also drops the generated columns that use it.
func (c *Catalog) dropColumn(t *Table, col *Column, cascade bool) error {
	var errs []error
	for _, other := range slices.Clone(t.Columns) {
		if !other.Generated.uses(col) {
			continue
		}
		if !cascade {
			return fmt.Errorf("column %q of %s is still used by the generated column %q", col.Name, t, other.Name)
		}
		errs = append(errs, c.dropColumn(t, other, true))
	}
	c.removeForeignKeys(func(ref *ForeignRef) bool { return slices.Contains(ref.Columns, col) })
	t.Columns = slices.DeleteFunc(t.Columns, func(other *Column) bool { return other == col })
	c.unlist(func(u Unmodelled) bool { return u.Column == col })
	for _, con := range slices.Clone(t.Constraints) {
		if slices.Contains(con.Columns, col) || slices.Contains(con.Include, col) {
			errs = append(errs, c.removeConstraint(t, con, cascade))
		}
	}
	for _, index := range slices.Clone(t.Indexes) {
		if index.Definition.uses(col) || index.Where.uses(col) {
			errs = append(errs, c.removeIndex(t, index, cascade))
		}
	}
	return errors.Join(errs...)
}

func (col *Column) setDefault(value *Expr) {
	col.Default = value
	if col.Identity == Serial {
		col.Identity = ""
	}
}

func (t *Table) renameColumn(from, to string) error {
	columns, err := t.columns([]string{from})
	if err != nil {
		return err
	}
	if t.findColumn(to) != nil {
		return columnExistsError(t, to)
	}
	columns[0].Name = to
	return nil
}

func (c *Catalog) renameTable(t *Table, to QName) error {
	if to == t.QName {
		return nil // SET SCHEMA to the schema that it is in
	}
	if err := c.claim(to); err != nil {
		return err
	}
	for i := range c.Unmodelled {
		if u := &c.Unmodelled[i]; u.Table == t && u.Kind == "index" {
			u.Name.Schema = to.Schema
		}
	}
	// A table is also a type.
	for _, ref := range c.typeRefs() {
		if ref.Type == nil && ref.Name == t.QName {
			ref.Name = to
		}
	}
	t.QName = to
	return nil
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
