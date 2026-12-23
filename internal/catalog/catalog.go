package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/josecabralf/dob/internal/lexer"
)

type Catalog struct {
	Tables     []*Table
	Types      []*Type
	Described  map[string]string
	Unmodelled []Unmodelled
}

type QName struct {
	Schema, Name string
}

var errNotModelled = errors.New("not modelled")

func existsError(name QName) error {
	return fmt.Errorf("%s already exists", name)
}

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

func (c *Catalog) isTaken(name QName) bool {
	return c.hasRelation(name) || c.isListed(name)
}

func (c *Catalog) claim(name QName) error {
	if c.hasRelation(name) {
		return existsError(name)
	}
	alreadyDropped := func(u Unmodelled) bool { return u.isRelation(name) }
	c.unlist(alreadyDropped)
	return nil
}

func (c *Catalog) table(name QName) (*Table, error) {
	if c.listedName(name) != name {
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
		rename(&c.Unmodelled[i].ListedOwner)
	}
	return c.errIfMentioned(from)
}

func (c *Catalog) errIfMentioned(text string) error {
	mentioned := mentions(text)
	if slices.ContainsFunc(c.expressions(), mentioned) {
		return errNotModelled
	}
	return nil
}

func (c *Catalog) errIfCascadeMayDropListed(t *Table, names ...string) error {
	for _, u := range c.Unmodelled {
		isClause := u.Kind == "" && (u.Column != nil || u.Constraint != nil)
		if isClause || t != nil && u.Table == t {
			continue
		}
		statement := &Expr{tokens: u.statement}
		if !slices.ContainsFunc(names, func(name string) bool { return !mentions(name)(statement) }) {
			return errNotModelled
		}
	}
	return nil
}

func mentions(text string) func(*Expr) bool {
	word := regexp.MustCompile(`(^|[^\pL\pN_])` + regexp.QuoteMeta(text) + `($|[^\pL\pN_])`)
	return func(e *Expr) bool {
		for i, t := range e.tokens {
			isName := t.Kind == lexer.Word || t.Kind == lexer.Quoted
			if isName && t.Text == text && e.refs[i] == nil && e.rows[i] == nil || t.Kind == lexer.String && word.MatchString(t.Raw) {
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

func (c *Catalog) drop(names []QName, cascade bool) error {
	names = slices.Clone(names)
	isGone := func(name QName) bool { return slices.Contains(names, name) }
	for i := 0; i < len(names); i++ {
		for _, t := range c.Tables {
			if t.Parent != nil && t.Parent.QName == names[i] {
				names = append(names, t.QName)
			}
		}
		for _, t := range c.Types {
			if t.Kind != Domain || t.Base.name() != names[i] || isGone(t.QName) {
				continue
			}
			if !cascade {
				return fmt.Errorf("type %s is still used by %s", names[i], t)
			}
			names = append(names, t.QName)
		}
	}
	c.unlist(func(u Unmodelled) bool {
		return u.Table != nil && isGone(u.Table.QName) || u.Type != nil && isGone(u.Type.QName) || isGone(u.ListedOwner) ||
			slices.ContainsFunc(names, u.isRelation)
	})
	// Postgres gives a foreign key a copy for each partition of its table, and drops both together.
	c.removeForeignKeys(func(ref *ForeignRef) bool {
		return isGone(ref.Table.QName) ||
			slices.ContainsFunc(c.Tables, func(t *Table) bool { return isGone(t.QName) && t.isInside(ref.Table) })
	})
	c.Tables = slices.DeleteFunc(c.Tables, func(t *Table) bool { return isGone(t.QName) })
	c.Types = slices.DeleteFunc(c.Types, func(t *Type) bool { return isGone(t.QName) })

	var errs []error
	for _, t := range c.Tables {
		for _, col := range slices.Clone(t.Columns) {
			if col.Default != nil && isGone(col.Default.literalType.name()) {
				if !cascade {
					return fmt.Errorf("type %s is still used by the default of the column %q of %s",
						col.Default.literalType.name(), col.Name, t)
				}
				col.Default = nil
			}
			if !isGone(col.Type.name()) {
				continue
			}
			if !cascade {
				return fmt.Errorf("type %s is still used by the column %q of %s", col.Type.name(), col.Name, t)
			}
			errs = append(errs, c.dropColumn(t, col, true))
		}
	}
	for _, t := range c.Types {
		for _, field := range slices.Clone(t.Fields) {
			if !isGone(field.Type.name()) {
				continue
			}
			if !cascade {
				return fmt.Errorf("type %s is still used by the attribute %q of %s", field.Type.name(), field.Name, t)
			}
			t.Fields = slices.DeleteFunc(t.Fields, func(other *Column) bool { return other == field })
		}
	}
	if cascade {
		for _, name := range names {
			errs = append(errs, c.errIfMentioned(name.Name), c.errIfCascadeMayDropListed(nil, name.Name))
		}
	}
	return errors.Join(errs...)
}

func (c *Catalog) dropSchema(schema string, cascade bool) error {
	var names []QName
	for _, t := range c.Tables {
		if t.Schema == schema {
			names = append(names, t.QName)
		}
	}
	for _, t := range c.Types {
		if t.Schema == schema {
			names = append(names, t.QName)
		}
	}
	if len(names) > 0 && !cascade {
		return fmt.Errorf("schema %s still has %s", schema, names[0])
	}
	c.unlist(func(u Unmodelled) bool { return u.Name.Schema == schema || u.ListedOwner.Schema == schema })
	err := c.drop(names, cascade)
	if cascade {
		err = errors.Join(err, c.errIfMentioned(schema), c.errIfCascadeMayDropListed(nil, schema))
	}
	return err
}

func (c *Catalog) typeRefs() []*TypeRef {
	var refs []*TypeRef
	for _, t := range c.Tables {
		for _, col := range t.Columns {
			refs = append(refs, &col.Type)
			if col.Default != nil {
				refs = append(refs, &col.Default.literalType)
			}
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

func (c *Catalog) hasRelation(name QName) bool {
	if c.findTable(name) != nil {
		return true
	}
	if t := c.findType(name); t != nil && t.Kind == Composite {
		return true
	}
	return c.findIndex(name) != nil
}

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

func qualified(path []string) QName {
	if len(path) == 1 {
		return QName{"public", path[0]}
	}
	return QName{path[len(path)-2], path[len(path)-1]}
}

func (c *Catalog) UndefinedTypes() []string {
	var names []string
	add := func(ref TypeRef) {
		name := ref.Name.String()
		known := ref.Type != nil || ref.Name.Schema == "pg_catalog" || c.Described[name] != "" ||
			c.isListed(ref.Name) || c.findTable(ref.Name) != nil
		if !known && !slices.Contains(names, name) {
			names = append(names, name)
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
