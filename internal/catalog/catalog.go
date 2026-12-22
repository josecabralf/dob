// Package catalog folds PostgreSQL statements into the schema that they produce.
package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/josecabralf/dob/internal/lexer"
)

// Catalog is the schema that the migrations read so far produce.
type Catalog struct {
	Tables     []*Table
	Types      []*Type
	Unmodelled []Unmodelled
}

// QName is a name with its schema.
type QName struct {
	Schema, Name string
}

// errNotModelled means that dob does not understand a statement, so it is listed and the run goes on.
// Any other error means that the statement contradicts the catalog, and it ends the run.
var errNotModelled = errors.New("not modelled")

func existsError(name QName) error {
	return fmt.Errorf("%s already exists", name)
}

// Apply changes the catalog as one statement of a migration file does.
func (c *Catalog) Apply(file string, stmt []lexer.Token) error {
	p := &parser{file: file, tokens: stmt}
	err := applyStatement(c, p)
	if errors.Is(err, errNotModelled) {
		c.Unmodelled = append(c.Unmodelled, Unmodelled{Object: excerpt(stmt), File: file, Line: stmt[0].Line})
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s:%d: %w", file, stmt[0].Line, err)
	}
	return nil
}

// String leaves out the schemas that Postgres searches by default.
func (n QName) String() string {
	switch n.Schema {
	case "", "public", "pg_catalog", "pg_temp":
		return n.Name
	}
	return n.Schema + "." + n.Name
}

func (c *Catalog) findTable(name QName) *Table {
	for _, t := range c.Tables {
		if t.QName == name {
			return t
		}
	}
	return nil
}

func (c *Catalog) findType(name QName) *Type {
	for _, t := range c.Types {
		if t.QName == name {
			return t
		}
	}
	return nil
}

// isTaken tells whether a new relation cannot get this name.
func (c *Catalog) isTaken(name QName) bool {
	return c.hasRelation(name) || c.isListed(name)
}

// claim makes sure that a new relation can have this name. Postgres accepted the statement,
// so a listed relation with the name is gone, for example because of a CASCADE.
func (c *Catalog) claim(name QName) error {
	if c.hasRelation(name) {
		return existsError(name)
	}
	c.unlist(func(u Unmodelled) bool { return u.isRelation(name) })
	return nil
}

// table returns the table that a statement names. A view or another relation
// that is only listed gives errNotModelled.
func (c *Catalog) table(name QName) (*Table, error) {
	// Postgres looks for a temporary table first.
	if name.Schema == "public" && c.isListed(QName{"pg_temp", name.Name}) {
		return nil, errNotModelled
	}
	if t := c.findTable(name); t != nil {
		return t, nil
	}
	if c.isListed(name) {
		return nil, errNotModelled
	}
	return nil, fmt.Errorf("table %s does not exist", name)
}

// renameSchema returns errNotModelled if an expression still has the old name.
func (c *Catalog) renameSchema(from, to string) error {
	rename := func(name *QName) {
		if name.Schema == from {
			name.Schema = to
		}
	}
	for _, t := range c.Tables {
		rename(&t.QName)
	}
	for _, t := range c.Types {
		rename(&t.QName)
	}
	for _, ref := range c.typeRefs() {
		rename(&ref.Name)
	}
	for i := range c.Unmodelled {
		rename(&c.Unmodelled[i].Name)
	}
	return c.checkMentions(from)
}

// checkMentions returns errNotModelled if an expression has this name or text. Only the names
// of columns change in an expression, so other names can be outdated.
func (c *Catalog) checkMentions(text string) error {
	mentioned := mentions(text)
	if slices.ContainsFunc(c.expressions(), mentioned) {
		return errNotModelled
	}
	return nil
}

func mentions(text string) func(*Expr) bool {
	word := regexp.MustCompile(`(^|[^\pL\pN_])` + regexp.QuoteMeta(text) + `($|[^\pL\pN_])`)
	return func(e *Expr) bool {
		for i, t := range e.tokens {
			isName := t.Kind == lexer.Word || t.Kind == lexer.Quoted
			if isName && t.Text == text && e.refs[i] == nil || t.Kind == lexer.String && word.MatchString(t.Raw) {
				return true
			}
		}
		return false
	}
}

func (c *Catalog) expressions() []*Expr {
	var all []*Expr
	for _, t := range c.Tables {
		for _, col := range t.Columns {
			all = append(all, col.Default, col.Generated)
		}
		for _, con := range t.Constraints {
			all = append(all, con.Check)
		}
		for _, index := range t.Indexes {
			all = append(all, index.Definition, index.Where)
		}
		if t.Partition != nil {
			all = append(all, t.Partition.Key)
		}
		all = append(all, t.Bound)
	}
	for _, t := range c.Types {
		all = append(all, t.Default)
		for _, con := range t.Checks {
			all = append(all, con.Check)
		}
	}
	return slices.DeleteFunc(all, func(e *Expr) bool { return e == nil })
}

// typeRefs returns every use of a type.
func (c *Catalog) typeRefs() []*TypeRef {
	var refs []*TypeRef
	for _, t := range c.Tables {
		for _, col := range t.Columns {
			refs = append(refs, &col.Type)
		}
	}
	for _, t := range c.Types {
		for _, field := range t.Fields {
			refs = append(refs, &field.Type)
		}
		if t.Kind == Domain {
			refs = append(refs, &t.Base)
		}
	}
	return refs
}

// relink points every expression and foreign key at the columns that its table has now.
func (c *Catalog) relink() {
	for _, t := range c.Tables {
		for _, col := range t.Columns {
			col.Generated = col.Generated.relinked(t)
		}
		if t.Partition != nil {
			t.Partition.Key = t.Partition.Key.relinked(t)
		}
		for _, con := range t.Constraints {
			if con.Ref == nil {
				continue
			}
			var columns []*Column
			for _, col := range con.Ref.Columns {
				columns = append(columns, cmp.Or(con.Ref.Table.findColumn(col.Name), col))
			}
			con.Ref.Columns = columns
		}
	}
}

// hasRelation tells whether a table, an index, or anything else that shares their names has this name.
func (c *Catalog) hasRelation(name QName) bool {
	if c.findTable(name) != nil {
		return true
	}
	if t := c.findType(name); t != nil && t.Kind == Composite {
		return true
	}
	return c.findIndex(name) != nil
}

// Fold applies the statements of one migration file.
func (c *Catalog) Fold(file, src string) error {
	tokens, err := lexer.Lex(src)
	if err != nil {
		return fmt.Errorf("%s:%w", file, err)
	}
	for _, stmt := range lexer.Statements(tokens) {
		if err := c.Apply(file, stmt); err != nil {
			return err
		}
	}
	return nil
}

// UndefinedTypes returns the types that columns use but nothing in the migrations explains.
func (c *Catalog) UndefinedTypes() []QName {
	var names []QName
	add := func(ref TypeRef) {
		known := ref.Type != nil || ref.Name.Schema == "pg_catalog" || c.isListed(ref.Name) || c.findTable(ref.Name) != nil
		if !known && !slices.Contains(names, ref.Name) {
			names = append(names, ref.Name)
		}
	}
	for _, t := range c.Tables {
		for _, col := range t.Columns {
			add(col.Type)
		}
	}
	for _, t := range c.Types {
		if t.Kind == Domain {
			add(t.Base)
		}
		for _, field := range t.Fields {
			add(field.Type)
		}
	}
	return names
}
